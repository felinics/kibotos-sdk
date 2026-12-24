# Written by scripts/sync.py from _async/upload.py. DO NOT EDIT.
"""Sends files, at once or in parts that can be continued."""

from __future__ import annotations

import contextlib
import io
import os
from collections.abc import Iterable, Iterator, Mapping
from typing import Any

from .._connect import protocol_error
from .._failures import file_error
from .._files import (
    CHUNK_BYTES,
    CONTENT_TIMEOUT,
    Digest,
    FileWriteResult,
    Source,
    fits,
    no_resumable_uploads,
    part_size,
    upload_headers,
    upload_path,
)
from .._retry import Retries
from .._session import SessionCredential
from ..errors import APIConnectionError, APIError, KibotosError
from ._io import blocking, chunks_of, sleep
from .plane import Plane


class Reader:
    """Cuts a source into parts of the size the server accepts."""

    def __init__(self, source: Source) -> None:
        if isinstance(source, (bytes, bytearray, memoryview)):
            source = io.BytesIO(source)
        self._chunks = chunks_of(source, CHUNK_BYTES)  # type: ignore[arg-type]
        self._rest = bytearray()
        self._ended = False

    def part(self, size: int) -> tuple[bytes, bool]:
        """The next part, and whether it is the last one."""
        # One byte more than asked for tells whether anything follows.
        while len(self._rest) <= size and not self._ended:
            chunk = next(self._chunks, None)
            if chunk is None:
                self._ended = True
            else:
                self._rest += chunk
        part = bytes(memoryview(self._rest)[:size])
        del self._rest[:size]
        return part, self._ended and not self._rest


class Upload:
    """One file on its way to a workspace or a build."""

    def __init__(
        self,
        plane: Plane,
        *,
        path: str = "",
        params: Mapping[str, Any] | None = None,
        create_only: bool = False,
    ) -> None:
        self._plane = plane
        self._path = path
        self._params = params
        self._create_only = create_only

    def send(self, source: Source) -> FileWriteResult:
        """Sends the file at a path, bytes, or a stream whose length is not known."""
        access = self._plane.credential()
        if isinstance(source, (str, os.PathLike)):
            size = (blocking(os.stat, source)).st_size
            if fits(access, size):
                return self._put_file(source, size)
            with blocking(open, source, "rb") as file:
                return self._resumable(Reader(file), size)
        if isinstance(source, (bytes, bytearray, memoryview)):
            if fits(access, len(source)):
                return self._put(bytes(source))
            return self._resumable(Reader(source), len(source))
        reader = Reader(source)
        first, last = reader.part(part_size(access))
        if last:
            return self._put(first)
        try:
            return self._resumable(reader, None, first)
        except APIError as error:
            if not no_resumable_uploads(error) or access.max_request_body_bytes:
                raise
        return self._put_stream(first, reader)

    # The whole file in one request

    def _put(self, data: bytes) -> FileWriteResult:
        def send(access: SessionCredential) -> FileWriteResult:
            digest = Digest()
            digest.update(data)
            return digest.check(self._request("PUT", access, data))

        return self._plane.attempt(send, repeat=not self._create_only)

    def _put_file(self, path: str | os.PathLike[str], size: int) -> FileWriteResult:
        def send(access: SessionCredential) -> FileWriteResult:
            digest = Digest()
            with blocking(open, path, "rb") as file:
                content = _digested(chunks_of(file, CHUNK_BYTES), digest)
                return digest.check(self._request("PUT", access, content, size=size))

        return self._plane.attempt(send, repeat=not self._create_only)

    def _put_stream(self, first: bytes, reader: Reader) -> FileWriteResult:
        """A stream can be read once, so this has one attempt."""
        digest = Digest()

        def content() -> Iterator[bytes]:
            yield first
            last = False
            while not last:
                part, last = reader.part(CHUNK_BYTES)
                if part:
                    yield part

        body = self._request("PUT", self._plane.credential(), _digested(content(), digest))
        return digest.check(body)

    # The file in parts

    def _resumable(
        self, reader: Reader, size: int | None, first: bytes | None = None
    ) -> FileWriteResult:
        limit = part_size(self._plane.credential())
        location = self._plane.attempt(lambda access: self._create(access, size), repeat=True)
        digest = Digest()
        try:
            part, last = (first, False) if first is not None else reader.part(limit)
            while True:
                offset = digest.size
                digest.update(part)
                body = self._append(location, part, offset, last)
                if last:
                    return digest.check(body)
                part, last = reader.part(limit)
        except BaseException:
            # Otherwise it stays for an hour, and a workspace holds a limited number.
            with contextlib.suppress(Exception):
                self._request("DELETE", self._plane.credential(), None, at=location, timeout=5)
            raise

    def _create(self, access: SessionCredential, size: int | None) -> str:
        """Creates an empty upload and returns its path."""
        headers: dict[str, str] = {}
        self._request(
            "POST",
            access,
            b"",
            headers=upload_headers(complete=False, length=size),
            received=headers,
        )
        return upload_path(access, self._url(access), headers.get("location"))

    def _append(self, location: str, part: bytes, offset: int, last: bool) -> bytes:
        """Sends one part, or what is missing of it after a failure."""
        retries = Retries(self._plane.http.config)
        sent = 0
        while True:

            def send(access: SessionCredential, start: int = sent) -> bytes:
                return self._request(
                    "PATCH",
                    access,
                    part[start:],
                    at=location,
                    headers=upload_headers(complete=last, length=None, offset=offset + start),
                )

            try:
                return self._plane.attempt(send, repeat=False)
            except (APIError, APIConnectionError) as error:
                conflict = isinstance(error, APIError) and error.code == "aborted"
                delay = 0.0 if conflict else retries.delay(error)
                if delay is None:
                    raise
                failure = error
            sleep(delay)
            held, complete = self._plane.attempt(
                lambda access: self._state(access, location), repeat=True
            )
            if held < offset + sent or held > offset + len(part):
                raise KibotosError("The upload was changed by someone else") from failure
            if held > offset + sent:
                retries = Retries(self._plane.http.config)
            elif conflict:
                raise failure
            sent = held - offset
            if sent == len(part) and not last:
                return b""
            if complete and not last:
                raise KibotosError("The upload was completed by someone else") from failure
            # A complete upload answers the empty rest with its result once more.

    def _state(self, access: SessionCredential, location: str) -> tuple[int, bool]:
        """How much of the upload has arrived, and whether it is complete."""
        headers: dict[str, str] = {}
        self._request(
            "HEAD",
            access,
            None,
            at=location,
            headers={"Upload-Draft-Interop-Version": "11"},
            received=headers,
        )
        try:
            return int(headers["upload-offset"]), headers.get("upload-complete") == "?1"
        except (KeyError, ValueError) as error:
            raise protocol_error("an upload without its offset") from error

    def _url(self, access: SessionCredential) -> str:
        return access._url or access.endpoint + self._path

    def _request(
        self,
        method: str,
        access: SessionCredential,
        content: bytes | Iterable[bytes] | None,
        *,
        at: str | None = None,
        headers: Mapping[str, str] | None = None,
        size: int | None = None,
        timeout: float | None = None,
        received: dict[str, str] | None = None,
    ) -> bytes:
        http = self._plane.http
        limit = timeout or max(http.config.timeout, CONTENT_TIMEOUT)
        sent = {"Content-Type": "application/octet-stream"} if content is not None else {}
        if size is not None:
            sent["Content-Length"] = str(size)
        if at is not None:
            sent["Upload-Draft-Interop-Version"] = "11"
        response = http.open(
            method,
            access.endpoint + at if at is not None else self._url(access),
            credential=access.credential,
            headers={**sent, **(headers or {})},
            params=self._params if at is None else None,
            content=content,
            timeout=limit,
        )
        body = http.read(response, limit, CHUNK_BYTES)
        if not response.is_success:
            raise file_error(response.status_code, response.headers, body)
        if received is not None:
            received.update({name.lower(): value for name, value in response.headers.items()})
        return body


def _digested(chunks: Iterable[bytes], digest: Digest) -> Iterator[bytes]:
    for chunk in chunks:
        digest.update(chunk)
        yield chunk
