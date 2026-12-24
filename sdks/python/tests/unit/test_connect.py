"""The Connect protocol and its errors, without I/O."""

from __future__ import annotations

import base64
import json
import struct

import pytest

from kibotos import (
    APIConnectionError,
    APIError,
    CapabilityUnavailableError,
    ConflictError,
    NotFoundError,
    PermissionDeniedError,
    RateLimitError,
    StorageFullError,
)
from kibotos._connect import MAX_FRAME_BYTES, FrameDecoder, encode_frame
from kibotos._failures import (
    closed_error,
    decode_error_detail,
    file_error,
    retry_after,
    rpc_error,
    rpc_error_response,
)

from .fake import file_failure, frame, rpc_failure


def test_frames_arrive_in_pieces() -> None:
    body = frame({"a": 1}) + frame({"b": "é" * 1000}) + frame({}, 2)
    for size in (1, 3, 7, 4096):
        decoder = FrameDecoder()
        messages = [
            message
            for start in range(0, len(body), size)
            for message in decoder.feed(body[start : start + size])
        ]
        decoder.finish()
        assert messages == [{"a": 1}, {"b": "é" * 1000}]


def test_a_frame_is_read_as_it_is_written() -> None:
    assert list(FrameDecoder().feed(encode_frame({"é": [1]}))) == [{"é": [1]}]


@pytest.mark.parametrize(
    ("body", "problem"),
    [
        (frame({}, 1), "compressed"),
        (frame({}, 3), "compressed"),
        (struct.pack(">BI", 0, 5) + b"nope!", "invalid JSON"),
        (struct.pack(">BI", 0, 2) + b"[]", "not a JSON object"),
        (struct.pack(">BI", 0, MAX_FRAME_BYTES + 1), "bytes"),
        (frame({}, 2) + b"x", "after the end"),
    ],
)
def test_malformed_streams(body: bytes, problem: str) -> None:
    with pytest.raises(APIError, match=problem) as error:
        list(FrameDecoder().feed(body))
    assert not error.value.retryable


def test_a_stream_without_an_end() -> None:
    decoder = FrameDecoder()
    list(decoder.feed(frame({"a": 1})))
    with pytest.raises(APIError, match="broke off") as error:
        decoder.finish()
    assert error.value.retryable


def test_the_end_of_a_stream_may_be_an_error() -> None:
    decoder = FrameDecoder()
    messages = decoder.feed(frame({"a": 1}) + frame({"error": {"code": "not_found"}}, 2))
    assert next(messages) == {"a": 1}
    with pytest.raises(NotFoundError):
        next(messages)


@pytest.mark.parametrize(
    ("code", "reason", "kind", "status"),
    [
        ("not_found", "not_found", NotFoundError, 404),
        ("permission_denied", "session_revoked", PermissionDeniedError, 403),
        ("failed_precondition", "conflict", ConflictError, 409),
        ("resource_exhausted", "resource_exhausted", RateLimitError, 429),
        # The reason decides, and not the code.
        ("resource_exhausted", "storage_full", StorageFullError, 507),
        ("unimplemented", "unsupported", CapabilityUnavailableError, 501),
        ("invalid_argument", "invalid_request", APIError, 400),
    ],
)
def test_reasons(code: str, reason: str, kind: type[APIError], status: int) -> None:
    for error in (
        rpc_error(rpc_failure(code, reason, stage="reading_file", message="why")),
        file_error(status, {}, json.dumps(file_failure(code, reason, message="why")).encode()),
    ):
        assert type(error) is kind
        assert (error.status, error.code, error.reason) == (status, code, reason)
        assert error.message == "why"


def test_the_detail_of_an_error() -> None:
    error = rpc_error(rpc_failure("unavailable", "unavailable", retryable=True, stage="placing"))
    assert (error.retryable, error.details) == (True, {"stage": "placing"})
    # Reason 99 and field 15 are of a newer server.
    newer = bytes([1 << 3, 99, 15 << 3 | 2, 2, 1, 2, 9 << 3, 0x80, 0x01])
    assert decode_error_detail(newer) == {"reason": "99", "acceptedBytes": "128"}
    value = base64.b64encode(newer).decode()
    detail = {"type": "type.googleapis.com/kibotos.ctrl.v1.ErrorDetail", "value": value}
    error = rpc_error({"code": "something_new", "message": "m", "details": [{}, detail]})
    assert (error.code, error.reason, error.details) == (
        "something_new",
        "99",
        {"accepted_bytes": 128},
    )


@pytest.mark.parametrize("value", ["", "!!", "CA", "eg", "eP8="])
def test_a_detail_that_cannot_be_read(value: str) -> None:
    detail = {"type": "kibotos.ctrl.v1.ErrorDetail", "value": value}
    error = rpc_error({"code": "not_found", "message": "m", "details": [detail]})
    assert isinstance(error, NotFoundError)
    assert error.reason is None


@pytest.mark.parametrize("body", [b"", b"<html>", b"[]", b'{"code": 5}'])
def test_errors_of_a_proxy(body: bytes) -> None:
    for error in (
        rpc_error_response(503, {"retry-after": "2"}, body),
        file_error(503, {"retry-after": "2"}, body),
    ):
        assert (error.code, error.retryable, error.retry_after) == ("unavailable", True, 2.0)
        assert "503" in error.message
    assert isinstance(file_error(413, {}, body), APIError)


def test_the_end_of_a_connection() -> None:
    error = closed_error(1011, "unavailable: the port was closed")
    assert isinstance(error, APIError)
    assert (error.code, error.message) == ("unavailable", "the port was closed")
    assert isinstance(closed_error(1006, ""), APIConnectionError)
    assert isinstance(closed_error(None, ""), APIConnectionError)


def test_retry_after() -> None:
    assert retry_after({"retry-after": "1.5"}) == 1.5
    assert retry_after({"retry-after": "Wed, 21 Oct 2015 07:28:00 GMT"}) == 0
    for value in ("soon", "nan", "inf", "-1", ""):
        assert retry_after({"retry-after": value}) is None
    assert retry_after({}) is None
