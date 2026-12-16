"""Long-polling wait loops shared by workspaces and volumes."""

from __future__ import annotations

import math
from collections.abc import Sequence
from time import monotonic
from typing import NoReturn, TypeVar

from pydantic import BaseModel

from ._transport import AsyncTransport, RetryBudgetExceeded, SyncTransport
from .errors import APIConnectionError, ResourceKind, WaitTimeoutError

MAX_SERVER_WAIT_SECONDS = 60
# Slack added to each request's client-side limit so the server's own 408 normally arrives first.
HTTP_TIMEOUT_BUFFER_SECONDS = 15.0

_M = TypeVar("_M", bound=BaseModel)


def _format_seconds(value: float) -> str:
    return str(int(value)) if float(value).is_integer() else str(value)


class _WaitState:
    """Budget bookkeeping shared by the sync and async loops."""

    def __init__(
        self, *, kind: ResourceKind, resource_id: str, statuses: Sequence[str], timeout: float
    ) -> None:
        if timeout <= 0:
            raise ValueError("timeout must be positive.")
        self.kind = kind
        self.resource_id = resource_id
        self.statuses = list(statuses)
        self.timeout = timeout
        self.deadline = monotonic() + timeout
        self.last_error: Exception | None = None
        self.last_timeout: WaitTimeoutError | None = None
        self.request_remaining = float(timeout)

    def next_request(self) -> tuple[list[tuple[str, str]], float]:
        """Return (params, client limit); raise `WaitTimeoutError` once the budget is spent."""
        # The budget is wall-clock: a 408 does not deduct the requested chunk.
        remaining = self.deadline - monotonic()
        if remaining <= 0:
            self._raise_timed_out()
        self.request_remaining = remaining
        chunk = min(MAX_SERVER_WAIT_SECONDS, max(1, math.ceil(remaining)))
        params = [("status", s) for s in self.statuses]
        params.append(("timeout", str(chunk)))
        # The limit is bound to this chunk (not the overall deadline) plus a grace period.
        limit = min(chunk, remaining) + HTTP_TIMEOUT_BUFFER_SECONDS
        return params, limit

    def handle_error(self, exc: Exception) -> None:
        """Classify a failed wait request: return to poll again, or raise."""
        if isinstance(exc, WaitTimeoutError):
            self.last_error = self.last_timeout = exc
            return
        if isinstance(exc, RetryBudgetExceeded):
            # A retry (5xx, network failure) would sleep past the budget.
            cause = exc.__cause__
            self.last_error = cause if isinstance(cause, Exception) else None
            if exc.chunk_only:
                # The chunk's limit ran out with budget left: poll again (next_request
                # reports exhaustion), sizing the next chunk from the remaining time.
                return
            self._raise_timed_out()
        if isinstance(exc, APIConnectionError) and exc.timed_out:
            # Re-poll while budget remains; next_request reports exhaustion.
            self.last_error = exc
            return
        raise exc

    def _raise_timed_out(self) -> NoReturn:
        raise self.timed_out() from self.last_error

    def timed_out(self) -> WaitTimeoutError:
        last = self.last_timeout
        resource = last.resource if last is not None else None
        last_status = resource.status if resource is not None else ""
        message = (
            f"Timed out after {_format_seconds(self.timeout)}s waiting for "
            f"{self.kind} {self.resource_id} to reach {' or '.join(self.statuses)}"
        )
        if last_status:
            message += f" (last status: {last_status})"
        return WaitTimeoutError(
            message,
            status=408,
            code="wait_timeout",
            request_id=last.request_id if last is not None else None,
            retryable=True,
            details=last.details if last is not None else None,
            resource_kind=self.kind,
            resource_id=self.resource_id,
            target_statuses=self.statuses,
            last_status=last_status,
            timeout=self.timeout,
        )


def wait_for(
    transport: SyncTransport,
    *,
    kind: ResourceKind,
    resource_id: str,
    path: str,
    statuses: Sequence[str],
    timeout: float,
    model: type[_M],
) -> _M:
    """Long-poll `GET path` in `<= 60s` server chunks until the resource reaches `statuses`.

    Budget exhaustion raises `WaitTimeoutError` chained from the last 408 or client timeout.
    """
    state = _WaitState(kind=kind, resource_id=resource_id, statuses=statuses, timeout=timeout)
    while True:
        params, limit = state.next_request()
        try:
            data = transport.request(
                "GET", path, params=params, timeout=limit, retry_timeouts=False,
                retry_budget=state.request_remaining, chunk_limit=limit,
            )
        except (WaitTimeoutError, APIConnectionError, RetryBudgetExceeded) as exc:
            state.handle_error(exc)
            continue
        return model.model_validate(data)


async def async_wait_for(
    transport: AsyncTransport,
    *,
    kind: ResourceKind,
    resource_id: str,
    path: str,
    statuses: Sequence[str],
    timeout: float,
    model: type[_M],
) -> _M:
    """Async counterpart of `wait_for`."""
    state = _WaitState(kind=kind, resource_id=resource_id, statuses=statuses, timeout=timeout)
    while True:
        params, limit = state.next_request()
        try:
            data = await transport.request(
                "GET", path, params=params, timeout=limit, retry_timeouts=False,
                retry_budget=state.request_remaining, chunk_limit=limit,
            )
        except (WaitTimeoutError, APIConnectionError, RetryBudgetExceeded) as exc:
            state.handle_error(exc)
            continue
        return model.model_validate(data)
