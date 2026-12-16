"""Error hierarchy for the Kibotos Python SDK."""

from __future__ import annotations

from dataclasses import dataclass
from datetime import datetime, timezone
from email.utils import parsedate_to_datetime
from typing import TYPE_CHECKING, Any, Literal

import httpx

if TYPE_CHECKING:
    from .models import ResourceFailure, Volume, Workspace

RETRYABLE_STATUS_CODES = frozenset({429, 500, 502, 503, 504})


class KibotosError(Exception):
    """Base exception for all Kibotos SDK errors."""


class APIConnectionError(KibotosError):
    """Raised when a network or transport error prevents receiving a response."""

    def __init__(
        self,
        message: str,
        *,
        original_error: Exception | None = None,
        timed_out: bool = False,
    ) -> None:
        super().__init__(message)
        self.original_error = original_error
        self.timed_out = timed_out


ResourceKind = Literal["workspace", "volume"]


@dataclass(frozen=True)
class ResourceSnapshot:
    """Resource state embedded in an error's details (for example a wait timeout)."""

    kind: ResourceKind
    id: str
    status: str
    zone: str
    failure: ResourceFailure | None = None
    workspace: Workspace | None = None
    volume: Volume | None = None


def _str_field(data: dict[str, Any], key: str) -> str:
    value = data.get(key)
    return value if isinstance(value, str) else ""


def _snapshot_from_details(details: dict[str, Any] | None) -> ResourceSnapshot | None:
    if not details:
        return None
    from pydantic import ValidationError

    from .models import ResourceFailure, Volume, Workspace

    for kind, key, model in (("workspace", "workspace", Workspace), ("volume", "volume", Volume)):
        raw = details.get(key)
        if not isinstance(raw, dict):
            continue
        full: Any
        try:
            full = model.model_validate(raw)
        except ValidationError:
            full = None
        failure: ResourceFailure | None
        if full is not None:
            failure = full.failure
        else:
            try:
                failure = (
                    ResourceFailure.model_validate(raw["failure"])
                    if isinstance(raw.get("failure"), dict)
                    else None
                )
            except ValidationError:
                failure = None
        return ResourceSnapshot(
            kind=kind,  # type: ignore[arg-type]
            id=_str_field(raw, "id"),
            status=_str_field(raw, "status"),
            zone=_str_field(raw, "zone"),
            failure=failure,
            workspace=full if kind == "workspace" else None,
            volume=full if kind == "volume" else None,
        )
    return None


class APIError(KibotosError):
    """Error returned by the Kibotos API."""

    def __init__(
        self,
        message: str,
        *,
        status: int,
        code: str,
        request_id: str | None = None,
        retryable: bool = False,
        details: dict[str, Any] | None = None,
    ) -> None:
        super().__init__(message)
        self.message = message
        self.status = status
        self.code = code
        self.request_id = request_id
        self.retryable = retryable
        self.details: dict[str, Any] = details if details is not None else {}

    def __str__(self) -> str:
        base = f"[{self.status} {self.code}] {self.message}"
        if self.request_id:
            return f"{base} (request_id={self.request_id})"
        return base


class AuthenticationError(APIError):
    """Raised on HTTP 401 authentication failures."""


class PermissionDeniedError(APIError):
    """Raised on HTTP 403 permission, zone access, suspension, or quota errors."""


class NotFoundError(APIError):
    """Raised on HTTP 404 when a requested resource does not exist."""


class ConflictError(APIError):
    """Raised on HTTP 409 state conflicts, attached volumes, or reused idempotency keys."""


class StorageFullError(APIError):
    """The target storage is full."""


class CapabilityUnavailableError(APIError):
    """The requested capability is unavailable."""


class UnexpectedStatusError(ConflictError):
    """Raised when a wait call observes a terminal or unexpected status."""

    @property
    def resource(self) -> ResourceSnapshot | None:
        """The resource snapshot carried in `details`, if any."""
        return _snapshot_from_details(self.details)


class RateLimitError(APIError):
    """Raised on HTTP 429 when rate limits are exceeded."""

    def __init__(
        self,
        message: str,
        *,
        status: int = 429,
        code: str = "rate_limited",
        request_id: str | None = None,
        retryable: bool = True,
        details: dict[str, Any] | None = None,
        retry_after: float | None = None,
    ) -> None:
        super().__init__(
            message,
            status=status,
            code=code,
            request_id=request_id,
            retryable=retryable,
            details=details,
        )
        self.retry_after = retry_after


class WaitTimeoutError(APIError):
    """Raised on HTTP 408, or by `wait()` when its time budget is exhausted.

    In the latter case `__cause__` is the last 408, client-side timeout, or (when a retry would
    pass the budget) the last 5xx / connection error.
    """

    def __init__(
        self,
        message: str,
        *,
        status: int,
        code: str,
        request_id: str | None = None,
        retryable: bool = False,
        details: dict[str, Any] | None = None,
        resource_kind: ResourceKind | None = None,
        resource_id: str | None = None,
        target_statuses: list[str] | None = None,
        last_status: str = "",
        timeout: float | None = None,
    ) -> None:
        super().__init__(
            message,
            status=status,
            code=code,
            request_id=request_id,
            retryable=retryable,
            details=details,
        )
        self.resource_kind = resource_kind
        self.resource_id = resource_id
        self.target_statuses: list[str] = list(target_statuses) if target_statuses else []
        self.last_status = last_status
        self.timeout = timeout

    @property
    def resource(self) -> ResourceSnapshot | None:
        """The resource snapshot carried in `details`, if any."""
        return _snapshot_from_details(self.details)


def parse_retry_after(value: str | None) -> float | None:
    """Parse an HTTP Retry-After header (seconds or HTTP-date) into delay seconds."""
    if not value:
        return None
    raw = value.strip()
    if not raw:
        return None
    try:
        seconds = float(raw)
        return max(0.0, seconds)
    except ValueError:
        pass
    try:
        dt = parsedate_to_datetime(raw)
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=timezone.utc)
        delta = (dt - datetime.now(timezone.utc)).total_seconds()
        return max(0.0, delta)
    except (TypeError, ValueError, OverflowError):
        return None


def error_from_response(response: httpx.Response) -> APIError:
    """Build the most specific APIError subclass from an HTTP error response."""
    status = response.status_code
    request_id = response.headers.get("Request-Id") or response.headers.get("request-id")
    code = "api_error"
    message = response.reason_phrase or f"HTTP {status}"
    retryable = status in RETRYABLE_STATUS_CODES
    details: dict[str, Any] = {}

    try:
        payload = response.json()
    except (ValueError, httpx.ResponseNotRead):
        payload = None

    if isinstance(payload, dict):
        err_obj = payload.get("error")
        if isinstance(err_obj, dict):
            if isinstance(err_obj.get("code"), str) and err_obj["code"]:
                code = err_obj["code"]
            if isinstance(err_obj.get("message"), str) and err_obj["message"]:
                message = err_obj["message"]
            if isinstance(err_obj.get("status"), int):
                status = err_obj["status"]
            if isinstance(err_obj.get("request_id"), str) and err_obj["request_id"]:
                request_id = err_obj["request_id"]
            if isinstance(err_obj.get("retryable"), bool):
                retryable = err_obj["retryable"]
            if isinstance(err_obj.get("details"), dict):
                details = err_obj["details"]

    kwargs: dict[str, Any] = {
        "status": status,
        "code": code,
        "request_id": request_id,
        "retryable": retryable,
        "details": details,
    }

    if response.status_code == 507 or code == "storage_full":
        kwargs["retryable"] = False
        return StorageFullError(message, **kwargs)
    if response.status_code == 501 or code == "capability_unavailable":
        kwargs["retryable"] = False
        return CapabilityUnavailableError(message, **kwargs)
    if response.status_code == 409 and code in {"template_unavailable", "pack_unavailable", "resource_exhausted"}:
        kwargs["retryable"] = False
        return ConflictError(message, **kwargs)
    if code == "wait_timeout" or status == 408:
        return WaitTimeoutError(message, **kwargs)
    if code == "unexpected_status":
        return UnexpectedStatusError(message, **kwargs)
    if status == 401:
        return AuthenticationError(message, **kwargs)
    if status == 403:
        return PermissionDeniedError(message, **kwargs)
    if status == 404:
        return NotFoundError(message, **kwargs)
    if status == 409:
        return ConflictError(message, **kwargs)
    if status == 429:
        retry_after = parse_retry_after(response.headers.get("Retry-After"))
        return RateLimitError(message, retry_after=retry_after, **kwargs)
    return APIError(message, **kwargs)


_MAX_CAUSE_DEPTH = 32


def _find_in_chain(err: BaseException | None, match: type[BaseException] | tuple[type[BaseException], ...]) -> Any:
    """Return the first exception in the `__cause__` chain (including `err`) of type `match`."""
    seen: set[int] = set()
    cur = err
    for _ in range(_MAX_CAUSE_DEPTH):
        if cur is None or id(cur) in seen:
            return None
        if isinstance(cur, match):
            return cur
        seen.add(id(cur))
        cur = cur.__cause__
    return None


def _find_api_error(err: BaseException | None) -> APIError | None:
    return _find_in_chain(err, APIError)  # type: ignore[no-any-return]


def resource_from_error(err: BaseException | None) -> ResourceSnapshot | None:
    """Extract the workspace or volume snapshot carried in an error's details."""
    api = _find_api_error(err)
    return _snapshot_from_details(api.details) if api is not None else None


def has_error_code(err: BaseException | None, *codes: str) -> bool:
    """Report whether `err` (or its cause chain) is an API error with one of `codes`."""
    api = _find_api_error(err)
    return api is not None and api.code in codes


_NOT_FOUND_CODES = frozenset(
    {
        "not_found",
        "workspace_not_found",
        "volume_not_found",
        "exposure_not_found",
        "template_not_found",
        "template_revision_not_found",
        "pack_not_found",
        "egress_not_found",
        "resolver_not_found",
        "file_not_found",
    }
)


def _status_or_code(err: BaseException | None, status: int, *codes: str) -> bool:
    api = _find_api_error(err)
    return api is not None and (api.status == status or api.code in codes)


def is_not_found(err: BaseException | None) -> bool:
    api = _find_api_error(err)
    return api is not None and (api.status == 404 or api.code in _NOT_FOUND_CODES)


def is_retryable(err: BaseException | None) -> bool:
    api = _find_api_error(err)
    return api.retryable if api is not None else False


def is_rate_limited(err: BaseException | None) -> bool:
    return _status_or_code(err, 429, "rate_limited")


def is_wait_timeout(err: BaseException | None) -> bool:
    if _find_in_chain(err, WaitTimeoutError) is not None:
        return True
    return _status_or_code(err, 408, "wait_timeout")


def is_unauthenticated(err: BaseException | None) -> bool:
    return _status_or_code(err, 401, "unauthenticated")


def is_unexpected_status(err: BaseException | None) -> bool:
    return has_error_code(err, "unexpected_status")


def is_storage_full(err: BaseException | None) -> bool:
    return _status_or_code(err, 507, "storage_full")


def is_capability_unavailable(err: BaseException | None) -> bool:
    return _status_or_code(err, 501, "capability_unavailable")


def is_template_unavailable(err: BaseException | None) -> bool:
    return has_error_code(err, "template_unavailable")


def is_pack_unavailable(err: BaseException | None) -> bool:
    return has_error_code(err, "pack_unavailable")


def is_resource_in_use(err: BaseException | None) -> bool:
    return has_error_code(err, "resource_in_use")


def is_invalid_state(err: BaseException | None) -> bool:
    return has_error_code(err, "invalid_state")


def is_resource_exhausted(err: BaseException | None) -> bool:
    return has_error_code(err, "resource_exhausted")


def is_operation_in_progress(err: BaseException | None) -> bool:
    return has_error_code(err, "operation_in_progress")


def is_capacity_unavailable(err: BaseException | None) -> bool:
    return has_error_code(err, "capacity_unavailable")


def is_permission_denied(err: BaseException | None) -> bool:
    return _status_or_code(err, 403, "permission_denied")


def is_conflict(err: BaseException | None) -> bool:
    api = _find_api_error(err)
    return api is not None and api.status == 409
