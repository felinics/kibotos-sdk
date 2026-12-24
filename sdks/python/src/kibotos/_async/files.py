"""Files of a workspace."""

from __future__ import annotations

import builtins
import contextlib
import os
from collections.abc import AsyncIterator
from types import TracebackType
from typing import Self, cast

import httpx2

from .._connect import protocol_error
from .._failures import connection_error, file_error
from .._files import (
    CONTENT_TIMEOUT,
    AsyncSource,
    FileEntry,
    FileEvent,
    FileWriteResult,
    Mode,
    Reading,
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
from ._io import Opening, blocking, sleep
from .plane import AsyncDataPlane, AsyncRPC
from .upload import AsyncUpload


class AsyncFiles:
    """The files of a workspace: ``workspace.files``.

    A path is absolute or relative to the home directory of the user. ``user`` is the user whose
    permissions apply: one the template declares, or ``root``.
    """

    def __init__(self, plane: AsyncDataPlane) -> None:
        self._plane = plane

    async def read(
        self,
        path: str,
        *,
        offset: int = 0,
        length: int | None = None,
        user: str | None = None,
    ) -> bytes:
        """Reads a file, or ``length`` bytes of it from ``offset`` on."""
        async with self.open(path, offset=offset, length=length, user=user) as file:
            return await file.read()

    async def read_text(
        self, path: str, *, encoding: str = "utf-8", user: str | None = None
    ) -> str:
        """Reads a text file."""
        return (await self.read(path, user=user)).decode(encoding)

    def open(
        self,
        path: str,
        *,
        offset: int = 0,
        length: int | None = None,
        user: str | None = None,
    ) -> Opening[AsyncFileReader, bytes]:
        """Opens a file for reading in chunks, for files that do not fit into memory.

        A download that breaks off goes on where it stopped.
        """
        # The generated function leaves out a user that is None.
        request = read_file._get_kwargs(path=remote_path(path), user=cast(str, user))
        reader = AsyncFileReader(self._plane, request["params"], Reading(offset, length))
        return Opening(reader._open())

    async def download(
        self, path: str, local_path: str | os.PathLike[str], *, user: str | None = None
    ) -> None:
        """Copies a file of the workspace to this computer.

        The local file is replaced once all of the content has arrived.
        """
        target = os.fspath(local_path)
        temporary = temporary_name(target)
        async with self.open(path, user=user) as source:
            try:
                with await blocking(open, temporary, "xb") as file:
                    async for chunk in source:
                        await blocking(file.write, chunk)
                await blocking(os.replace, temporary, target)
            except BaseException:
                with contextlib.suppress(OSError):
                    os.unlink(temporary)
                raise

    async def write(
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
        return await self._upload(path, mode, create_only, user).send(data)

    async def upload(
        self,
        source: AsyncSource,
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
        return await self._upload(path, mode, create_only, user).send(source)

    def _upload(
        self, path: str, mode: Mode | None, create_only: bool, user: str | None
    ) -> AsyncUpload:
        query = file_query(path, user=user, mode=mode, create_only=create_only)
        request = write_file._get_kwargs(**query)
        return AsyncUpload(
            self._plane, path=request["url"], params=request["params"], create_only=create_only
        )

    async def stat(self, path: str, *, user: str | None = None) -> FileEntry:
        """Describes a path. A link is not followed."""
        request: rpc.StatRequest = {"path": remote_path(path), "user": user or ""}
        return entry_of(await self._client(repeat=True).stat(request))

    async def exists(self, path: str, *, user: str | None = None) -> bool:
        """Whether there is anything at a path."""
        try:
            await self.stat(path, user=user)
        except NotFoundError as error:
            # A 404 without a reason is not from the workspace.
            if error.reason != "not_found":
                raise
            return False
        return True

    async def list(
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
        response = await self._client(repeat=True).list_dir(request)
        return [parse_entry(entry) for entry in response.get("entries", [])]

    async def make_dir(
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
        return entry_of(await self._client(repeat=False).make_dir(request))

    async def move(self, source: str, destination: str, *, user: str | None = None) -> FileEntry:
        """Moves or renames a file or directory."""
        request: rpc.MoveRequest = {
            "source": remote_path(source),
            "destination": remote_path(destination),
            "user": user or "",
        }
        return entry_of(await self._client(repeat=False).move(request))

    async def remove(self, path: str, *, user: str | None = None) -> None:
        """Deletes a file, or a directory with everything in it."""
        request: rpc.RemoveRequest = {"path": remote_path(path), "user": user or ""}
        await self._client(repeat=False).remove(request)

    def watch(self, path: str, *, user: str | None = None) -> Opening[AsyncFileWatch, FileEvent]:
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
        return Opening(AsyncFileWatch(self._client(repeat=True).watch_dir(request))._open())

    def _client(self, *, repeat: bool) -> rpc.AsyncFilesystemServiceClient:
        return rpc.AsyncFilesystemServiceClient(AsyncRPC(self._plane, repeat=repeat))


class AsyncFileReader:
    """A file that is being read. Iterate over it to get chunks of bytes."""

    def __init__(self, plane: AsyncDataPlane, params: dict[str, str], reading: Reading) -> None:
        self._plane = plane
        self._params = params
        self._reading = reading
        self._retries = Retries(plane.http.config)
        self._response: httpx2.Response | None = None
        self._chunks: AsyncIterator[bytes] | None = None

    @property
    def size(self) -> int | None:
        """The size of the whole file, also when only a part of it is read."""
        return self._reading.size

    @property
    def etag(self) -> str | None:
        """Identifies the content. Another value means that the file was changed."""
        return self._reading.etag

    async def _open(self) -> Self:
        await self._plane.attempt(self._request, repeat=True)
        return self

    async def _request(self, access: Access) -> None:
        http = self._plane.http
        limit = max(http.config.timeout, CONTENT_TIMEOUT)
        response = await http.open(
            "GET",
            access.endpoint + read_file._get_kwargs(path="")["url"],
            credential=access.credential,
            headers={"Accept-Encoding": "identity", **self._reading.headers()},
            params=self._params,
            timeout=limit,
        )
        if response.status_code not in (200, 206):
            body = await http.read(response, limit)
            if response.status_code == 416:
                self._reading.past_the_end(response.headers)
                return
            raise file_error(response.status_code, response.headers, body)
        try:
            self._reading.opened(response.status_code, response.headers)
        except BaseException:
            await response.aclose()
            raise
        self._response = response
        self._chunks = response.aiter_raw()

    async def _next(self) -> bytes | None:
        while not self._reading.complete:
            error: APIError | APIConnectionError
            try:
                if self._chunks is None:
                    await self._plane.attempt(self._request, repeat=True)
                    continue
                chunk = await anext(self._chunks, None)
                if chunk is not None:
                    self._reading.received(len(chunk))
                    self._retries = Retries(self._plane.http.config)
                    return chunk
                error = interrupted_download()
            except httpx2.RequestError as cause:
                error = connection_error(cause)
            await self.close()
            delay = self._retries.delay(error)
            if delay is None:
                raise error
            await sleep(delay)
        await self.close()
        return None

    async def read(self) -> bytes:
        """Reads everything that is left."""
        content = bytearray()
        while (chunk := await self._next()) is not None:
            content += chunk
        return bytes(content)

    def __aiter__(self) -> Self:
        return self

    async def __anext__(self) -> bytes:
        chunk = await self._next()
        if chunk is None:
            raise StopAsyncIteration
        return chunk

    async def close(self) -> None:
        response, self._response, self._chunks = self._response, None, None
        if response is not None:
            await response.aclose()

    async def __aenter__(self) -> Self:
        return self

    async def __aexit__(
        self,
        kind: type[BaseException] | None,
        error: BaseException | None,
        traceback: TracebackType | None,
    ) -> None:
        await self.close()


class AsyncFileWatch:
    """Iterate over it to get the changes of a directory. Close it to stop watching."""

    def __init__(self, stream: AsyncIterator[rpc.WatchDirResponse]) -> None:
        self._stream = stream

    async def _open(self) -> Self:
        if "started" not in await anext(self._stream, {}):
            raise protocol_error("a watch stream without its first event")
        return self

    def __aiter__(self) -> Self:
        return self

    async def __anext__(self) -> FileEvent:
        async for event in self._stream:
            if "filesystem" in event:
                return parse_event(event["filesystem"])
        raise StopAsyncIteration

    async def close(self) -> None:
        await self._stream.aclose()  # type: ignore[attr-defined]

    async def __aenter__(self) -> Self:
        return self

    async def __aexit__(
        self,
        kind: type[BaseException] | None,
        error: BaseException | None,
        traceback: TracebackType | None,
    ) -> None:
        await self.close()
