"""The exceptions of the SDK.

One hierarchy covers the v1 API and the connection to a workspace, which reports
the same kinds of failures in another form.
"""

from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass
from typing import TYPE_CHECKING, Any

if TYPE_CHECKING:
    from ._process import ProcessResult

__all__ = [
    "APIConnectionError",
    "APIError",
    "AuthenticationError",
    "CapabilityUnavailableError",
    "CommandError",
    "ConflictError",
    "KibotosError",
    "NotFoundError",
    "PermissionDeniedError",
    "RateLimitError",
    "ResourceFailure",
    "ResourceSnapshot",
    "StorageFullError",
    "UnexpectedStatusError",
    "WaitTimeoutError",
    "has_error_code",
    "is_capability_unavailable",
    "is_capacity_unavailable",
    "is_conflict",
    "is_invalid_state",
    "is_not_found",
    "is_operation_in_progress",
    "is_pack_unavailable",
    "is_permission_denied",
    "is_rate_limited",
    "is_resource_exhausted",
    "is_resource_in_use",
    "is_retryable",
    "is_storage_full",
    "is_template_unavailable",
    "is_unauthenticated",
    "is_unexpected_status",
    "is_wait_timeout",
    "resource_from_error",
]


class KibotosError(Exception):
    """Base class of every error the SDK raises on purpose."""


class APIConnectionError(KibotosError):
    """No complete answer was received. ``__cause__`` is the error of the HTTP client."""

    def __init__(self, message: str, *, timed_out: bool = False, sent: bool = True) -> None:
        super().__init__(message)
        self.timed_out = timed_out
        """Whether the time limit of the request was reached."""
        self.sent = sent
        """False when the request certainly did not reach the server."""


class CommandError(KibotosError):
    """A command run with ``check=True`` did not exit with 0."""

    def __init__(self, argv: list[str], result: ProcessResult) -> None:
        self.argv = argv
        self.result = result
        """What the command left behind, its output included."""
        how = result.termination_reason
        if how == "exited":
            how = f"exited with {result.exit_code}"
        elif result.signal is not None:
            how = f"{how} (signal {result.signal})"
        message = f"{argv[0]!r} {how}"
        if result.stderr.strip():
            message += f": {result.stderr.strip()[-500:]}"
        super().__init__(message)


@dataclass(frozen=True)
class ResourceFailure:
    """Why a workspace, volume or build failed."""

    code: str
    message: str
    retryable: bool


@dataclass(frozen=True)
class ResourceSnapshot:
    """The resource an error is about, as it was when the error happened."""

    kind: str
    """``workspace``, ``volume`` or ``build``."""
    id: str
    status: str
    zone: str
    failure: ResourceFailure | None = None


class APIError(KibotosError):
    """The API or a workspace answered with an error."""

    def __init__(
        self,
        message: str,
        *,
        status: int,
        code: str,
        request_id: str | None = None,
        retryable: bool = False,
        details: Mapping[str, Any] | None = None,
        reason: str | None = None,
        retry_after: float | None = None,
    ) -> None:
        super().__init__(message)
        self.message = message
        self.status = status
        """The HTTP status, or the one that corresponds to the error of a workspace."""
        self.code = code
        """What went wrong, for programs, for example ``invalid_state``."""
        self.request_id = request_id
        self.retryable = retryable
        """Whether the same request can succeed later."""
        self.details: dict[str, Any] = dict(details or {})
        self.reason = reason
        """The reason a workspace gave, for example ``storage_full``. None from the v1 API."""
        self.retry_after = retry_after
        """The seconds the server asked to wait before another attempt."""

    def __str__(self) -> str:
        text = f"[{self.status} {self.code}] {self.message}"
        return f"{text} (request_id={self.request_id})" if self.request_id else text

    @property
    def resource(self) -> ResourceSnapshot | None:
        """The workspace, volume or build the error is about, when the error names one."""
        return snapshot(self.details)


class AuthenticationError(APIError):
    """The API key or session is missing, wrong or expired (401)."""


class PermissionDeniedError(APIError):
    """The API key or the organization may not do this (403)."""


class NotFoundError(APIError):
    """The resource, file or process does not exist (404)."""


class ConflictError(APIError):
    """The current state, or a limit of the organization, does not allow this (409)."""


class UnexpectedStatusError(ConflictError):
    """A resource ended in a status other than the awaited one, for example ``failed``."""


class RateLimitError(APIError):
    """Too many requests, or too many things at once (429)."""


class StorageFullError(APIError):
    """There is no space left (507)."""


class CapabilityUnavailableError(APIError):
    """The deployment or the workspace does not support this (501)."""


class WaitTimeoutError(APIError):
    """The awaited status was not reached in time. The resource keeps changing regardless."""


_KINDS = ("workspace", "volume", "build")


def snapshot(details: Mapping[str, Any]) -> ResourceSnapshot | None:
    """The resource in the details of an error. For the SDK itself."""
    for kind in _KINDS:
        raw = details.get(kind)
        if not isinstance(raw, Mapping):
            continue

        def text(key: str, source: Mapping[str, Any] = raw) -> str:
            value = source.get(key)
            return value if isinstance(value, str) else ""

        failure = raw.get("failure")
        return ResourceSnapshot(
            kind=kind,
            id=text("id"),
            status=text("status"),
            zone=text("zone"),
            failure=ResourceFailure(
                code=text("code", failure),
                message=text("message", failure),
                retryable=failure.get("retryable") is True,
            )
            if isinstance(failure, Mapping)
            else None,
        )
    return None


def _api_error(error: BaseException | None) -> APIError | None:
    """The first APIError among an error and its causes."""
    seen: set[int] = set()
    while error is not None and id(error) not in seen:
        if isinstance(error, APIError):
            return error
        seen.add(id(error))
        error = error.__cause__
    return None


def resource_from_error(error: BaseException | None) -> ResourceSnapshot | None:
    """The workspace, volume or build an error or one of its causes is about."""
    found = _api_error(error)
    return found.resource if found is not None else None


def has_error_code(error: BaseException | None, *codes: str) -> bool:
    """Whether an error or one of its causes is an API error with one of the codes."""
    found = _api_error(error)
    return found is not None and found.code in codes


def _is(error: BaseException | None, kind: type[APIError]) -> bool:
    return isinstance(_api_error(error), kind)


def is_not_found(error: BaseException | None) -> bool:
    return _is(error, NotFoundError)


def is_retryable(error: BaseException | None) -> bool:
    """Whether an ``APIError`` says so in ``retryable``. False for an ``APIConnectionError``."""
    found = _api_error(error)
    return found is not None and found.retryable


def is_rate_limited(error: BaseException | None) -> bool:
    return _is(error, RateLimitError)


def is_wait_timeout(error: BaseException | None) -> bool:
    return _is(error, WaitTimeoutError)


def is_unauthenticated(error: BaseException | None) -> bool:
    return _is(error, AuthenticationError)


def is_unexpected_status(error: BaseException | None) -> bool:
    return _is(error, UnexpectedStatusError)


def is_storage_full(error: BaseException | None) -> bool:
    return _is(error, StorageFullError)


def is_capability_unavailable(error: BaseException | None) -> bool:
    return _is(error, CapabilityUnavailableError)


def is_permission_denied(error: BaseException | None) -> bool:
    return _is(error, PermissionDeniedError)


def is_conflict(error: BaseException | None) -> bool:
    return _is(error, ConflictError)


def is_template_unavailable(error: BaseException | None) -> bool:
    return has_error_code(error, "template_unavailable")


def is_pack_unavailable(error: BaseException | None) -> bool:
    return has_error_code(error, "pack_unavailable")


def is_resource_in_use(error: BaseException | None) -> bool:
    return has_error_code(error, "resource_in_use")


def is_invalid_state(error: BaseException | None) -> bool:
    return has_error_code(error, "invalid_state")


def is_resource_exhausted(error: BaseException | None) -> bool:
    return has_error_code(error, "resource_exhausted")


def is_operation_in_progress(error: BaseException | None) -> bool:
    return has_error_code(error, "operation_in_progress")


def is_capacity_unavailable(error: BaseException | None) -> bool:
    return has_error_code(error, "capacity_unavailable")
