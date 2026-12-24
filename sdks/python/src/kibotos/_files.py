"""Files of a workspace and uploads, as far as it does no I/O."""

from __future__ import annotations

import datetime
import hashlib
import json
import os
import re
import secrets
from collections.abc import AsyncIterable, Iterable, Mapping
from dataclasses import dataclass
from typing import IO, Any, Final, Literal, TypeAlias
from urllib.parse import urljoin, urlsplit

from ._connect import protocol_error
from ._gen import rpc
from ._gen.files.models.put_result import PutResult
from ._session import SessionCredential
from .errors import APIError, CapabilityUnavailableError, ConflictError, KibotosError

EntryType: TypeAlias = Literal["file", "directory", "symlink", "other"] | str
FileEventType: TypeAlias = Literal["create", "write", "remove", "rename", "chmod"] | str
Mode: TypeAlias = int | str
"""Permissions as a number, such as 0o644, or as octal digits, such as "0644"."""

CHUNK_BYTES: Final = 1 << 20
MAX_PART_BYTES: Final = 16 << 20
"""How much of a file is held in memory at most."""
CONTENT_TIMEOUT: Final = 120.0
"""The shortest time limit for sending or receiving a piece of a file."""
INTEROP_VERSION: Final = 11


@dataclass(frozen=True)
class FileEntry:
    """A file, directory or link in a workspace."""

    path: str
    """The absolute path."""
    name: str
    type: EntryType
    """``file``, ``directory``, ``symlink`` or ``other``."""
    size_bytes: int
    """The size of a file, and 0 for everything else."""
    mode: int
    """The permission bits, for example 0o644."""
    modified_at: datetime.datetime | None
    uid: int
    gid: int
    symlink_target: str | None = None
    """Where a link leads."""


@dataclass(frozen=True)
class FileEvent:
    """A path in a watched directory may have changed."""

    type: FileEventType
    """``create``, ``write``, ``remove``, ``rename`` or ``chmod``."""
    path: str
    entry: FileEntry | None = None
    """What is there now. None when it is gone."""


@dataclass(frozen=True)
class FileWriteResult:
    """A file that was written."""

    path: str
    """The absolute path."""
    size_bytes: int
    sha256: str
    """The checksum in hexadecimal. The SDK has compared it with what it sent."""


def parse_entry(raw: rpc.EntryInfo) -> FileEntry:
    modified = raw.get("modifiedAt")
    return FileEntry(
        path=raw.get("path", ""),
        name=raw.get("name", ""),
        type=_lower(raw.get("type", ""), "ENTRY_TYPE_"),
        size_bytes=int(raw.get("sizeBytes", "0")),
        mode=raw.get("mode", 0),
        modified_at=parse_time(modified) if modified else None,
        uid=raw.get("uid", 0),
        gid=raw.get("gid", 0),
        symlink_target=raw.get("symlinkTarget"),
    )


def entry_of(raw: Mapping[str, Any]) -> FileEntry:
    if "entry" not in raw:
        raise protocol_error("an answer without the entry")
    return parse_entry(raw["entry"])


def parse_event(raw: rpc.FilesystemEvent) -> FileEvent:
    return FileEvent(
        type=_lower(raw.get("type", ""), "FILESYSTEM_EVENT_TYPE_"),
        path=raw.get("path", ""),
        entry=parse_entry(raw["entry"]) if "entry" in raw else None,
    )


def _lower(value: str, prefix: str) -> str:
    return value.removeprefix(prefix).lower()


def parse_time(text: str) -> datetime.datetime:
    # Servers send nanoseconds, of which Python takes six digits.
    return datetime.datetime.fromisoformat(re.sub(r"(\.\d{6})\d+", r"\1", text))


def octal(mode: Mode | None) -> str | None:
    if mode is None:
        return None
    text = f"{mode:04o}" if isinstance(mode, int) else mode.removeprefix("0o")
    if not re.fullmatch(r"[0-7]{1,4}", text):
        raise ValueError(f'mode must be like 0o644 or "0644", got {mode!r}')
    return text


def mode_bits(mode: Mode | None) -> int:
    text = octal(mode)
    return int(text, 8) if text is not None else 0


def file_query(
    path: str | os.PathLike[str],
    *,
    user: str | None,
    mode: Mode | None = None,
    create_only: bool = False,
) -> dict[str, Any]:
    """The arguments of the generated function that writes a file."""
    query: dict[str, Any] = {"path": remote_path(path)}
    if user is not None:
        query["user"] = user
    if create_only:
        query["create_only"] = "true"
    # None leaves the default to the server. The generated function would send its own.
    return {**query, "mode": octal(mode)}


def remote_path(path: str | os.PathLike[str]) -> str:
    text = path if isinstance(path, str) else os.fspath(path)
    if not text:
        raise ValueError("path must not be empty")
    return text


# Reading


class Reading:
    """How far a file has been read, so that a broken download goes on where it stopped."""

    def __init__(self, offset: int, length: int | None) -> None:
        if offset < 0:
            raise ValueError("offset must not be negative")
        if length is not None and length < 1:
            raise ValueError("length must be at least 1")
        self.position = offset
        self._end = offset + length if length is not None else None
        self.etag: str | None = None
        self.size: int | None = None
        """The size of the whole file."""
        self.finished = False

    def headers(self) -> dict[str, str]:
        if self.position == 0 and self._end is None:
            return {}
        last = self._end - 1 if self._end is not None else ""
        headers = {"Range": f"bytes={self.position}-{last}"}
        if self.etag is not None:
            headers["If-Range"] = self.etag
        return headers

    def opened(self, status: int, headers: Mapping[str, str]) -> None:
        """Takes in the head of a response, the first one or one that continues."""
        etag = headers.get("etag")
        start, size = 0, int(headers.get("content-length", "0"))
        if status == 206:
            match = re.fullmatch(r"bytes (\d+)-(\d+)/(\d+)", headers.get("content-range", ""))
            if match is None:
                raise protocol_error("a part of a file without its position")
            start, size = int(match[1]), int(match[3])
        if start != self.position or (self.etag is not None and etag != self.etag):
            raise ConflictError(
                "The file was changed while it was read", status=409, code="file_changed"
            )
        self.etag = etag
        self.size = size
        self._end = min(self._end, size) if self._end is not None else size

    def past_the_end(self, headers: Mapping[str, str]) -> None:
        """Takes in the head of a response that says there is nothing at this position."""
        if match := re.fullmatch(r"bytes \*/(\d+)", headers.get("content-range", "")):
            self.size = int(match[1])
        self.etag = headers.get("etag", self.etag)
        self.finished = True

    def received(self, count: int) -> None:
        self.position += count

    @property
    def complete(self) -> bool:
        return self.finished or (self._end is not None and self.position >= self._end)


def interrupted_download() -> APIError:
    return APIError(
        "The file ended before its announced length",
        status=503,
        code="unavailable",
        retryable=True,
    )


# Writing

Source: TypeAlias = "str | os.PathLike[str] | bytes | IO[bytes] | Iterable[bytes]"
AsyncSource: TypeAlias = "Source | AsyncIterable[bytes]"


class Digest:
    """Compares what was written with what was sent."""

    def __init__(self) -> None:
        self._sha256 = hashlib.sha256()
        self.size = 0

    def update(self, data: bytes) -> None:
        self._sha256.update(data)
        self.size += len(data)

    def check(self, body: bytes) -> FileWriteResult:
        try:
            result = PutResult.from_dict(json.loads(body))
        except (KeyError, TypeError, ValueError) as error:
            raise protocol_error("an upload without a result") from error
        if result.size_bytes != self.size or result.sha256 != self._sha256.hexdigest():
            raise KibotosError(
                f"{result.path} was written with other content than was sent: "
                f"{result.size_bytes} of {self.size} bytes"
            )
        return FileWriteResult(result.path, result.size_bytes, result.sha256)


def upload_headers(
    *, complete: bool, length: int | None, offset: int | None = None
) -> dict[str, str]:
    headers = {
        "Upload-Draft-Interop-Version": str(INTEROP_VERSION),
        "Upload-Complete": "?1" if complete else "?0",
    }
    if length is not None:
        headers["Upload-Length"] = str(length)
    if offset is not None:
        headers["Upload-Offset"] = str(offset)
        headers["Content-Type"] = "application/partial-upload"
    return headers


def upload_path(access: SessionCredential, url: str, location: str | None) -> str:
    """The path of a created upload. The credential must not go anywhere else."""
    parts = urlsplit(urljoin(url, location or ""))
    if not location or f"{parts.scheme}://{parts.netloc}" != access.endpoint or parts.query:
        raise protocol_error("an upload without a usable location")
    return parts.path


def part_size(access: SessionCredential) -> int:
    limit = access.max_request_body_bytes
    return min(limit, MAX_PART_BYTES) if limit else MAX_PART_BYTES


def fits(access: SessionCredential, size: int) -> bool:
    limit = access.max_request_body_bytes
    return limit == 0 or size <= limit


def no_resumable_uploads(error: BaseException) -> bool:
    """Whether this workspace or directory only takes whole files."""
    return isinstance(error, CapabilityUnavailableError)


def temporary_name(path: str) -> str:
    """A name beside the file, so that the finished one can be moved into place."""
    directory, name = os.path.split(path)
    return os.path.join(directory, f".{name}.{secrets.token_hex(4)}.part")
