"""Long-polling wait loops shared by workspaces and volumes."""

from __future__ import annotations

import math
from collections.abc import Sequence
from time import monotonic
from typing import Any, TypeVar

from pydantic import BaseModel

from ._transport import AsyncTransport, SyncTransport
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
        self.remaining = float(timeout)
        self.last_error: Exception | None = None
        self.last_timeout: WaitTimeoutError | None = None

    def next_request(self) -> tuple[list[tuple[str, str]], float, int] | None:
        """Return (params, client limit, chunk), or None once the budget is spent."""
        self.remaining = min(self.remaining, self.deadline - monotonic())
        if self.remaining <= 0:
            return None
        chunk = min(MAX_SERVER_WAIT_SECONDS, max(1, math.ceil(self.remaining)))
        params = [("status", s) for s in self.statuses]
        params.append(("timeout", str(chunk)))
        # The limit is bound to this chunk (not the overall deadline) plus a grace period.
        limit = min(chunk, self.remaining) + HTTP_TIMEOUT_BUFFER_SECONDS
        return params, limit, chunk

    def on_server_timeout(self, exc: WaitTimeoutError, chunk: int) -> bool:
        """Record a server 408; return True while budget remains."""
        self.last_error = self.last_timeout = exc
        self.remaining = min(self.remaining - chunk, self.deadline - monotonic())
        return self.remaining > 0

    def on_client_timeout(self, exc: APIConnectionError) -> None:
        self.last_error = exc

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


def _raise_timed_out(state: _WaitState) -> Any:
    raise state.timed_out() from state.last_error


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
        nxt = state.next_request()
        if nxt is None:
            _raise_timed_out(state)
        params, limit, chunk = nxt  # type: ignore[misc]
        try:
            data = transport.request(
                "GET", path, params=params, timeout=limit, retry_timeouts=False,
            )
        except WaitTimeoutError as exc:
            if not state.on_server_timeout(exc, chunk):
                _raise_timed_out(state)
            continue
        except APIConnectionError as exc:
            if not exc.timed_out:
                raise
            # Re-poll while budget remains; the loop head reports exhaustion.
            state.on_client_timeout(exc)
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
        nxt = state.next_request()
        if nxt is None:
            _raise_timed_out(state)
        params, limit, chunk = nxt  # type: ignore[misc]
        try:
            data = await transport.request(
                "GET", path, params=params, timeout=limit, retry_timeouts=False,
            )
        except WaitTimeoutError as exc:
            if not state.on_server_timeout(exc, chunk):
                _raise_timed_out(state)
            continue
        except APIConnectionError as exc:
            if not exc.timed_out:
                raise
            state.on_client_timeout(exc)
            continue
        return model.model_validate(data)
