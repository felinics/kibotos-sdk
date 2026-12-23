"""The Connect protocol with JSON bodies, as far as it does no I/O."""

from __future__ import annotations

import json
import struct
from collections.abc import Iterator, Mapping
from typing import Any, Final

from ._failures import rpc_error
from .errors import APIError

UNARY_HEADERS: Final = {
    "Content-Type": "application/json",
    "Connect-Protocol-Version": "1",
    "Accept-Encoding": "identity",
}
STREAM_HEADERS: Final = {
    "Content-Type": "application/connect+json",
    "Connect-Protocol-Version": "1",
    "Accept-Encoding": "identity",
    "Connect-Accept-Encoding": "identity",
}
# No answer comes near these. They bound what a broken server can make the client hold.
MAX_FRAME_BYTES: Final = 16 << 20
MAX_UNARY_BYTES: Final = 64 << 20
# Process and watch streams carry a heartbeat every 10 seconds.
STREAM_READ_TIMEOUT: Final = 45.0

_COMPRESSED: Final = 0x01
_END: Final = 0x02
_HEADER: Final = struct.Struct(">BI")


def encode(message: Mapping[str, Any]) -> bytes:
    return json.dumps(message, separators=(",", ":"), ensure_ascii=False).encode()


def encode_frame(message: Mapping[str, Any]) -> bytes:
    body = encode(message)
    return _HEADER.pack(0, len(body)) + body


def protocol_error(problem: str) -> APIError:
    return APIError(
        f"The workspace sent a malformed answer: {problem}", status=502, code="internal"
    )


def decode(body: bytes) -> dict[str, Any]:
    try:
        value = json.loads(body)
    except ValueError as error:
        raise protocol_error("invalid JSON") from error
    if not isinstance(value, dict):
        raise protocol_error("not a JSON object")
    return value


class FrameDecoder:
    """Cuts the body of a stream into messages."""

    def __init__(self) -> None:
        self._buffer = bytearray()
        self._ended = False

    def feed(self, chunk: bytes) -> Iterator[dict[str, Any]]:
        if self._ended:
            if chunk:
                raise protocol_error("data after the end of the stream")
            return
        self._buffer += chunk
        while len(self._buffer) >= _HEADER.size:
            flags, size = _HEADER.unpack_from(self._buffer)
            if size > MAX_FRAME_BYTES:
                raise protocol_error(f"a message of {size} bytes")
            if len(self._buffer) < _HEADER.size + size:
                return
            body = bytes(self._buffer[_HEADER.size : _HEADER.size + size])
            del self._buffer[: _HEADER.size + size]
            if flags & _COMPRESSED:
                raise protocol_error("a compressed message, which was not asked for")
            message = decode(body)
            if flags & _END:
                self._ended = True
                error = message.get("error")
                if isinstance(error, Mapping):
                    raise rpc_error(error)
                if self._buffer:
                    raise protocol_error("data after the end of the stream")
                return
            yield message

    def finish(self) -> None:
        """Call it at the end of the body, which must come after the end of the stream."""
        if not self._ended:
            raise APIError(
                "The stream of the workspace broke off",
                status=503,
                code="unavailable",
                retryable=True,
            )
