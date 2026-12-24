# Written by scripts/sync.py from _async/files.py. DO NOT EDIT.
"""Files of a workspace."""

from __future__ import annotations

import builtins
import contextlib
import os
from collections.abc import Iterator
from types import TracebackType
from typing import Self, cast

import httpx2

from .._connect import protocol_error
from .._failures import connection_error, file_error
from .._files import (
    CONTENT_TIMEOUT,
    FileEntry,
    FileEvent,
    FileWriteResult,
    Mode,
    Reading,
    Source,
    entry_of,
    file_query,
    interrupted_download,
    mode_bits,
    parse_entry,
    parse_event,
    remote_path,
    temporary_name,
)
from .._gen import rpc
from .._gen.files.api.files import read_file, write_file
from .._retry import Retries
from .._session import Access
from ..errors import APIConnectionError, APIError, NotFoundError
from ._io import blocking, sleep
from .plane import RPC, DataPlane
from .upload import Upload


class Files:
    """The files of a workspace: ``workspace.files``.

    A path is absolute or relative to the home directory of the user. ``user`` is the user whose
    permissions apply: one the template declares, or ``root``.
    """

    def __init__(self, plane: DataPlane) -> None:
        self._plane = plane

    def read(
        self,
        path: str,
        *,
        offset: int = 0,
        length: int | None = None,
        user: str | None = None,
    ) -> bytes:
        """Reads a file, or ``length`` bytes of it from ``offset`` on."""
        with self.open(path, offset=offset, length=length, user=user) as file:
            return file.read()

    def read_text(self, path: str, *, encoding: str = "utf-8", user: str | None = None) -> str:
        """Reads a text file."""
        return (self.read(path, user=user)).decode(encoding)

    def open(
        self,
        path: str,
        *,
        offset: int = 0,
        length: int | None = None,
        user: str | None = None,
    ) -> FileReader:
        """Opens a file for reading in chunks, for files that do not fit into memory.

        A download that breaks off goes on where it stopped.
        """
        # The generated function leaves out a user that is None.
        request = read_file._get_kwargs(path=remote_path(path), user=cast(str, user))
        reader = FileReader(self._plane, request["params"], Reading(offset, length))
        return reader._open()

    def download(
        self, path: str, local_path: str | os.PathLike[str], *, user: str | None = None
    ) -> None:
        """Copies a file of the workspace to this computer.

        The local file is replaced once all of the content has arrived.
        """
        target = os.fspath(local_path)
        temporary = temporary_name(target)
        with self.open(path, user=user) as source:
            try:
                with blocking(open, temporary, "xb") as file:
                    for chunk in source:
                        blocking(file.write, chunk)
                blocking(os.replace, temporary, target)
            except BaseException:
                with contextlib.suppress(OSError):
                    os.unlink(temporary)
                raise

    def write(
        self,
        path: str,
        data: bytes | str,
        *,
        mode: Mode | None = None,
        create_only: bool = False,
        user: str | None = None,
    ) -> FileWriteResult:
        """Creates or replaces a file. Directories that are missing are created.

        Without ``mode`` only the user can read the file (``0o600``). With ``create_only`` an
        existing file is an error instead.
        """
        if isinstance(data, str):
            data = data.encode()
        elif not isinstance(data, (bytes, bytearray, memoryview)):
            raise TypeError(f"data must be bytes or str, got {type(data).__name__}; see upload()")
        return self._upload(path, mode, create_only, user).send(data)

    def upload(
        self,
        source: Source,
        path: str,
        *,
        mode: Mode | None = None,
        create_only: bool = False,
        user: str | None = None,
    ) -> FileWriteResult:
        """Copies a file of this computer, or a stream, to a path in the workspace.

        ``source`` is a path, a file opened in binary mode, or an iterable of bytes. A large file
        is sent in parts, and goes on where it stopped when the connection breaks. The file
        appears in the workspace once all of the content has arrived.
        """
        return self._upload(path, mode, create_only, user).send(source)

    def _upload(self, path: str, mode: Mode | None, create_only: bool, user: str | None) -> Upload:
        query = file_query(path, user=user, mode=mode, create_only=create_only)
        request = write_file._get_kwargs(**query)
        return Upload(
            self._plane, path=request["url"], params=request["params"], create_only=create_only
        )

    def stat(self, path: str, *, user: str | None = None) -> FileEntry:
        """Describes a path. A link is not followed."""
        request: rpc.StatRequest = {"path": remote_path(path), "user": user or ""}
        return entry_of(self._client(repeat=True).stat(request))

    def exists(self, path: str, *, user: str | None = None) -> bool:
        """Whether there is anything at a path."""
        try:
            self.stat(path, user=user)
        except NotFoundError as error:
            # A 404 without a reason is not from the workspace.
            if error.reason != "not_found":
                raise
            return False
        return True

    def list(
        self, path: str, *, depth: int = 1, user: str | None = None
    ) -> builtins.list[FileEntry]:
        """Lists a directory, sorted by path. ``depth`` 2 includes what its directories contain.

        The largest ``depth`` is 64.
        """
        if not 1 <= depth <= 64:
            raise ValueError(f"depth must be from 1 to 64, got {depth}")
        request: rpc.ListDirRequest = {
            "path": remote_path(path),
            "depth": depth,
            "user": user or "",
        }
        response = self._client(repeat=True).list_dir(request)
        return [parse_entry(entry) for entry in response.get("entries", [])]

    def make_dir(
        self, path: str, *, mode: Mode | None = None, user: str | None = None
    ) -> FileEntry:
        """Creates a directory and those above it. Raises a ``ConflictError`` if it exists.

        The permissions are ``0o755`` unless ``mode`` says otherwise.
        """
        request: rpc.MakeDirRequest = {
            "path": remote_path(path),
            "mode": mode_bits(mode),
            "user": user or "",
        }
        return entry_of(self._client(repeat=False).make_dir(request))

    def move(self, source: str, destination: str, *, user: str | None = None) -> FileEntry:
        """Moves or renames a file or directory."""
        request: rpc.MoveRequest = {
            "source": remote_path(source),
            "destination": remote_path(destination),
            "user": user or "",
        }
        return entry_of(self._client(repeat=False).move(request))

    def remove(self, path: str, *, user: str | None = None) -> None:
        """Deletes a file, or a directory with everything in it."""
        request: rpc.RemoveRequest = {"path": remote_path(path), "user": user or ""}
        self._client(repeat=False).remove(request)

    def watch(self, path: str, *, user: str | None = None) -> FileWatch:
        """Reports changes of the entries of a directory, but not of those in its subdirectories.

        Every change after this call causes at least one event. When the connection breaks, the
        iteration raises an error, because changes may have been missed: list the directory and
        watch it again.
        """
        request: rpc.WatchDirRequest = {
            "path": remote_path(path),
            "includeEntry": True,
            "user": user or "",
        }
        return FileWatch(self._client(repeat=True).watch_dir(request))._open()

    def _client(self, *, repeat: bool) -> rpc.FilesystemServiceClient:
        return rpc.FilesystemServiceClient(RPC(self._plane, repeat=repeat))


class FileReader:
    """A file that is being read. Iterate over it to get chunks of bytes."""

    def __init__(self, plane: DataPlane, params: dict[str, str], reading: Reading) -> None:
        self._plane = plane
        self._params = params
        self._reading = reading
        self._retries = Retries(plane.http.config)
        self._response: httpx2.Response | None = None
        self._chunks: Iterator[bytes] | None = None

    @property
    def size(self) -> int | None:
        """The size of the whole file, also when only a part of it is read."""
        return self._reading.size

    @property
    def etag(self) -> str | None:
        """Identifies the content. Another value means that the file was changed."""
        return self._reading.etag

    def _open(self) -> Self:
        self._plane.attempt(self._request, repeat=True)
        return self

    def _request(self, access: Access) -> None:
        http = self._plane.http
        limit = max(http.config.timeout, CONTENT_TIMEOUT)
        response = http.open(
            "GET",
            access.endpoint + read_file._get_kwargs(path="")["url"],
            credential=access.credential,
            headers={"Accept-Encoding": "identity", **self._reading.headers()},
            params=self._params,
            timeout=limit,
        )
        if response.status_code not in (200, 206):
            body = http.read(response, limit)
            if response.status_code == 416:
                self._reading.past_the_end(response.headers)
                return
            raise file_error(response.status_code, response.headers, body)
        try:
            self._reading.opened(response.status_code, response.headers)
        except BaseException:
            response.close()
            raise
        self._response = response
        self._chunks = response.iter_raw()

    def _next(self) -> bytes | None:
        while not self._reading.complete:
            error: APIError | APIConnectionError
            try:
                if self._chunks is None:
                    self._plane.attempt(self._request, repeat=True)
                    continue
                chunk = next(self._chunks, None)
                if chunk is not None:
                    self._reading.received(len(chunk))
                    self._retries = Retries(self._plane.http.config)
                    return chunk
                error = interrupted_download()
            except httpx2.RequestError as cause:
                error = connection_error(cause)
            self.close()
            delay = self._retries.delay(error)
            if delay is None:
                raise error
            sleep(delay)
        self.close()
        return None

    def read(self) -> bytes:
        """Reads everything that is left."""
        content = bytearray()
        while (chunk := self._next()) is not None:
            content += chunk
        return bytes(content)

    def __iter__(self) -> Self:
        return self

    def __next__(self) -> bytes:
        chunk = self._next()
        if chunk is None:
            raise StopIteration
        return chunk

    def close(self) -> None:
        response, self._response, self._chunks = self._response, None, None
        if response is not None:
            response.close()

    def __enter__(self) -> Self:
        return self

    def __exit__(
        self,
        kind: type[BaseException] | None,
        error: BaseException | None,
        traceback: TracebackType | None,
    ) -> None:
        self.close()


class FileWatch:
    """Iterate over it to get the changes of a directory. Close it to stop watching."""

    def __init__(self, stream: Iterator[rpc.WatchDirResponse]) -> None:
        self._stream = stream

    def _open(self) -> Self:
        if "started" not in next(self._stream, {}):
            raise protocol_error("a watch stream without its first event")
        return self

    def __iter__(self) -> Self:
        return self

    def __next__(self) -> FileEvent:
        for event in self._stream:
            if "filesystem" in event:
                return parse_event(event["filesystem"])
        raise StopIteration

    def close(self) -> None:
        self._stream.close()  # type: ignore[attr-defined]

    def __enter__(self) -> Self:
        return self

    def __exit__(
        self,
        kind: type[BaseException] | None,
        error: BaseException | None,
        traceback: TracebackType | None,
    ) -> None:
        self.close()
