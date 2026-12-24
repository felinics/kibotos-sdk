"""Turns the errors of the v1 API and of a workspace into exceptions. No I/O."""

from __future__ import annotations

import base64
import email.utils
import json
import re
import ssl
import time
from collections.abc import Mapping, Sequence
from http import HTTPStatus
from typing import Any, Final

import httpx2

from ._gen import rpc
from .errors import (
    APIConnectionError,
    APIError,
    AuthenticationError,
    CapabilityUnavailableError,
    ConflictError,
    NotFoundError,
    PermissionDeniedError,
    RateLimitError,
    ResourceSnapshot,
    StorageFullError,
    UnexpectedStatusError,
    WaitTimeoutError,
    snapshot,
)

RETRYABLE_STATUSES: Final = frozenset({429, 500, 502, 503, 504})
_BY_STATUS: Final[Mapping[int, type[APIError]]] = {
    401: AuthenticationError,
    403: PermissionDeniedError,
    404: NotFoundError,
    408: WaitTimeoutError,
    409: ConflictError,
    429: RateLimitError,
    501: CapabilityUnavailableError,
    507: StorageFullError,
}
_BY_CODE: Final[Mapping[str, type[APIError]]] = {
    "capability_unavailable": CapabilityUnavailableError,
    "storage_full": StorageFullError,
    "unexpected_status": UnexpectedStatusError,
    "wait_timeout": WaitTimeoutError,
}
# The API says these can pass, but nothing the SDK does in a few seconds changes them.
_NOT_WORTH_RETRYING: Final = frozenset(
    {"template_unavailable", "pack_unavailable", "resource_exhausted"}
)


def _json_object(body: bytes) -> dict[str, Any]:
    try:
        value = json.loads(body)
    except ValueError:
        return {}
    return value if isinstance(value, dict) else {}


def _text(value: object) -> str:
    return value if isinstance(value, str) else ""


def _phrase(status: int) -> str:
    try:
        return HTTPStatus(status).phrase
    except ValueError:
        return "unknown status"


def retry_after(headers: Mapping[str, str]) -> float | None:
    """The seconds of a Retry-After header, which holds a number or a date."""
    raw = headers.get("retry-after", "").strip()
    if not raw:
        return None
    if re.fullmatch(r"\d+(\.\d+)?", raw):
        return float(raw)
    try:
        return max(0.0, email.utils.parsedate_to_datetime(raw).timestamp() - time.time())
    except ValueError:
        return None


def api_error(status: int, headers: Mapping[str, str], body: bytes) -> APIError:
    """An error response of the v1 API."""
    raw = _json_object(body).get("error")
    error = raw if isinstance(raw, Mapping) else {}
    code = _text(error.get("code"))
    if not error:
        # Something between the client and the API answered.
        code = {501: "capability_unavailable", 507: "storage_full"}.get(status, "http_error")
    flag = error.get("retryable")
    retryable = flag if isinstance(flag, bool) else status in RETRYABLE_STATUSES
    if status in (501, 507) or (status == 409 and code in _NOT_WORTH_RETRYING):
        retryable = False
    raw_details = error.get("details")
    details = raw_details if isinstance(raw_details, Mapping) else {}
    kind = _BY_CODE.get(code) or _BY_STATUS.get(status, APIError)
    message = _text(error.get("message")) or f"HTTP {status} {_phrase(status)}"
    if kind is UnexpectedStatusError:
        # The server's own sentence names neither the resource nor what went wrong.
        message = final_status(details) or message
    return kind(
        message,
        status=status,
        code=code or "http_error",
        request_id=_text(error.get("request_id")) or headers.get("request-id"),
        retryable=retryable,
        details=details,
        retry_after=retry_after(headers),
    )


def final_status(details: Mapping[str, Any]) -> str | None:
    """What became of the resource in the details of an error, or None when there is none."""
    resource = snapshot(details)
    if resource is None or not resource.status:
        return None
    return f"The {resource.kind} {resource.id} ended as {resource.status}{why(resource)}"


def why(resource: ResourceSnapshot) -> str:
    """The failure of a resource as the end of a sentence."""
    failure = resource.failure
    if failure is None:
        return ""
    if not failure.message:
        return f": {failure.code}"
    return f": {failure.message.rstrip('.')} ({failure.code})"


def invalid_response(status: int, headers: Mapping[str, str], problem: str) -> APIError:
    """A success whose body the SDK cannot use."""
    return APIError(
        f"The answer could not be understood: {problem}",
        status=status,
        code="invalid_response",
        request_id=headers.get("request-id"),
    )


# How the codes of Connect correspond to HTTP, which is also what the file API answers with.
_CONNECT_STATUS: Final[Mapping[str, int]] = {
    "canceled": 499,
    "unknown": 500,
    "invalid_argument": 400,
    "deadline_exceeded": 504,
    "not_found": 404,
    "already_exists": 409,
    "permission_denied": 403,
    "resource_exhausted": 429,
    "failed_precondition": 409,
    "aborted": 409,
    "out_of_range": 400,
    "unimplemented": 501,
    "internal": 500,
    "unavailable": 503,
    "data_loss": 500,
    "unauthenticated": 401,
}
_STATUS_CONNECT: Final[Mapping[int, str]] = {
    400: "invalid_argument",
    401: "unauthenticated",
    403: "permission_denied",
    404: "not_found",
    408: "deadline_exceeded",
    409: "aborted",
    429: "resource_exhausted",
    501: "unimplemented",
    502: "unavailable",
    503: "unavailable",
    504: "unavailable",
}
_BY_REASON: Final[Mapping[str, tuple[type[APIError], int]]] = {
    "unauthenticated": (AuthenticationError, 401),
    "session_expired": (AuthenticationError, 401),
    "session_revoked": (PermissionDeniedError, 403),
    "permission_denied": (PermissionDeniedError, 403),
    "not_found": (NotFoundError, 404),
    "conflict": (ConflictError, 409),
    "resource_exhausted": (RateLimitError, 429),
    "storage_full": (StorageFullError, 507),
    "capability_unavailable": (CapabilityUnavailableError, 501),
    "unsupported": (CapabilityUnavailableError, 501),
}
_CAMEL: Final = re.compile(r"_([a-z])")


def workspace_error(
    code: str,
    message: str,
    detail: Mapping[str, Any] | None = None,
    *,
    request_id: str | None = None,
    retry_after: float | None = None,
) -> APIError:
    """An error of a workspace: its reason decides about the class, then its Connect code."""
    detail = {
        _CAMEL.sub(lambda m: m[1].upper(), key): value for key, value in (detail or {}).items()
    }
    reason = _text(detail.get("reason")).removeprefix("FAILURE_REASON_").lower()
    if reason == "unspecified":
        reason = ""
    status = _CONNECT_STATUS.get(code, 500)
    kind = _BY_STATUS.get(status, APIError)
    if reason in _BY_REASON:
        kind, status = _BY_REASON[reason]
    stage = _text(detail.get("stage")).removeprefix("FAILURE_STAGE_").lower()
    details: dict[str, Any] = {} if stage in ("", "unspecified") else {"stage": stage}
    for name, key in (("acceptedBytes", "accepted_bytes"), ("inputOffset", "input_offset")):
        try:
            details[key] = int(detail[name])
        except (KeyError, TypeError, ValueError):
            continue
    return kind(
        message or _text(detail.get("message")) or code,
        status=status,
        code=code,
        request_id=request_id,
        retryable=detail.get("retryable") is True or (not detail and code == "unavailable"),
        details=details,
        reason=reason or None,
        retry_after=retry_after,
    )


def file_error(status: int, headers: Mapping[str, str], body: bytes) -> APIError:
    """An error response of the file API or of the handshake of a service connection."""
    raw = _json_object(body)
    detail = raw.get("detail")
    code = _text(raw.get("code")) or _STATUS_CONNECT.get(status, "unknown")
    error = workspace_error(
        code,
        _text(raw.get("message")) or f"HTTP {status} {_phrase(status)}",
        detail if isinstance(detail, Mapping) else None,
        request_id=headers.get("request-id"),
        retry_after=retry_after(headers),
    )
    if "upload-offset" in headers:
        error.details["upload_offset"] = headers["upload-offset"]
    return error


def rpc_error(
    raw: Mapping[str, Any], headers: Mapping[str, str] | None = None, status: int = 0
) -> APIError:
    """The error object of the Connect protocol, or the status of an answer without one."""
    headers = headers or {}
    details = raw.get("details")
    return workspace_error(
        _text(raw.get("code")) or _STATUS_CONNECT.get(status, "unknown"),
        _text(raw.get("message")) or (f"HTTP {status} {_phrase(status)}" if status else ""),
        _error_detail(details if isinstance(details, Sequence) else []),
        request_id=headers.get("request-id"),
        retry_after=retry_after(headers),
    )


def rpc_error_response(status: int, headers: Mapping[str, str], body: bytes) -> APIError:
    return rpc_error(_json_object(body), headers, status)


def _error_detail(details: Sequence[Any]) -> dict[str, Any] | None:
    for detail in details:
        if not isinstance(detail, Mapping):
            continue
        if _text(detail.get("type")).rpartition("/")[2] != rpc.ERROR_DETAIL_TYPE:
            continue
        value = _text(detail.get("value"))
        try:
            return decode_error_detail(base64.b64decode(value + "=" * (-len(value) % 4)))
        except (ValueError, IndexError):
            continue
    return None


def decode_error_detail(data: bytes) -> dict[str, Any]:
    """Reads an ErrorDetail, which Connect sends in the binary form of Protocol Buffers."""
    position = 0

    def varint() -> int:
        nonlocal position
        value = shift = 0
        while True:
            byte = data[position]
            position += 1
            value |= (byte & 0x7F) << shift
            if byte < 0x80:
                return value
            shift += 7

    result: dict[str, Any] = {}
    while position < len(data):
        tag = varint()
        wire = tag & 7
        value: int | bytes
        if wire == 0:
            value = varint()
        else:
            size = {1: 8, 5: 4}.get(wire) or (varint() if wire == 2 else -1)
            if size < 0 or position + size > len(data):
                raise ValueError("malformed error detail")
            value = data[position : position + size]
            position += size
        name, kind = rpc.ERROR_DETAIL_FIELDS.get(tag >> 3, ("", "bool"))
        if not name:
            continue
        if kind == "str":
            if isinstance(value, bytes):
                result[name] = value.decode("utf-8", "replace")
        elif isinstance(value, bytes):
            continue
        elif kind == "bool":
            result[name] = bool(value)
        elif kind == "int64":
            result[name] = str(value)
        elif not isinstance(kind, str):
            result[name] = kind.get(value, str(value))
    return result


def closed_error(code: int | None, reason: str) -> APIError | APIConnectionError:
    """How a service connection ended, when not with close code 1000."""
    if code is None:
        return APIConnectionError("The connection to the workspace was interrupted")
    name, _, message = reason.partition(": ")
    if name in _CONNECT_STATUS:
        return workspace_error(name, message or f"The connection was closed: {name}")
    return APIConnectionError(
        f"The connection to the workspace was closed with code {code}"
        + (f": {reason}" if reason else "")
    )


def connection_error(error: Exception, timeout: float | None = None) -> APIConnectionError:
    """An error of the HTTP client."""
    timed_out = isinstance(error, httpx2.TimeoutException)
    if timed_out:
        limit = f" after {timeout:g} seconds" if timeout is not None else ""
        message = f"The request timed out{limit}"
    else:
        message = f"Connection failed: {error or type(error).__name__}"
    sent = not isinstance(
        error,
        (
            httpx2.ConnectError,
            httpx2.ConnectTimeout,
            httpx2.PoolTimeout,
            httpx2.UnsupportedProtocol,
            httpx2.ProxyError,
        ),
    )
    result = APIConnectionError(message, timed_out=timed_out, sent=sent)
    result.__cause__ = error
    return result


def is_certificate_error(error: BaseException | None) -> bool:
    """Whether the certificate was refused, which no retry changes."""
    seen: set[int] = set()
    while error is not None and id(error) not in seen:
        if isinstance(error, ssl.SSLCertVerificationError):
            return True
        seen.add(id(error))
        error = error.__cause__ or error.__context__
    return False


def can_retry(error: BaseException) -> bool:
    """Whether the same request may succeed a moment later."""
    if isinstance(error, APIConnectionError):
        return not is_certificate_error(error)
    return (
        isinstance(error, APIError) and error.retryable and not isinstance(error, WaitTimeoutError)
    )
