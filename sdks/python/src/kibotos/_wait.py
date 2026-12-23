"""Waiting for a status, which takes any number of requests. No I/O."""

from __future__ import annotations

import math
from collections.abc import Mapping, Sequence
from typing import Any, Final

from ._config import Config
from ._retry import Deadline, Retries
from .errors import (
    APIConnectionError,
    APIError,
    UnexpectedStatusError,
    WaitTimeoutError,
)

DEFAULT_WAIT: Final = 30.0
"""How long ``wait`` waits."""
DEFAULT_READY_WAIT: Final = 300.0
"""How long ``create``, ``start`` and ``stop`` wait."""
# The server waits up to 60 seconds in one request.
MAX_REQUEST_SECONDS: Final = 60
# The server's own answer should come before the time limit of the HTTP client.
EXTRA_SECONDS: Final = 15.0


class Wait:
    """How far a wait has come."""

    def __init__(
        self, config: Config, kind: str, id: str, status: str | Sequence[str], timeout: float
    ) -> None:
        # What the server says about an unknown status is better than a guess here.
        self.statuses: list[Any] = [status] if isinstance(status, str) else list(status)
        if not self.statuses:
            raise ValueError("wait needs at least one status")
        if not timeout > 0:
            raise ValueError("timeout must be positive")
        self._kind = kind
        self._id = id
        self._timeout = timeout
        self._last: WaitTimeoutError | None = None
        self._retries = Retries(config)
        self.deadline = Deadline(timeout)

    def seconds(self) -> int:
        """What to ask the server for next. Raises WaitTimeoutError when no time is left."""
        remaining = self.deadline.remaining
        if remaining <= 0:
            raise self._timed_out()
        return min(MAX_REQUEST_SECONDS, max(1, math.ceil(remaining)))

    def request_timeout(self, seconds: int) -> float:
        return min(seconds, max(0.0, self.deadline.remaining)) + EXTRA_SECONDS

    def failed(self, error: APIError | APIConnectionError) -> float:
        """The seconds to sleep before the next request, or an exception when there is none."""
        if isinstance(error, WaitTimeoutError):
            self._last = error
            return 0
        if isinstance(error, APIConnectionError) and error.timed_out:
            return 0
        delay = self._retries.delay(error)
        if delay is None:
            raise error
        if delay >= self.deadline.remaining:
            raise self._timed_out() from error
        return delay

    def _timed_out(self) -> WaitTimeoutError:
        last = self._last.resource if self._last is not None else None
        message = (
            f"The {self._kind} {self._id} did not become {' or '.join(self.statuses)} "
            f"within {self._timeout:g} seconds"
        )
        if last is not None and last.status:
            message += f", its status is {last.status}"
        error = WaitTimeoutError(
            message,
            status=408,
            code="wait_timeout",
            request_id=self._last.request_id if self._last is not None else None,
            retryable=True,
            details=self._last.details if self._last is not None else None,
        )
        error.__cause__ = self._last
        return error


def ended_badly(kind: str, resource: Mapping[str, Any]) -> UnexpectedStatusError:
    """For a resource that reached a final status other than the wanted one."""
    failure = resource.get("failure") or {}
    why = f": {failure['message']}" if failure.get("message") else ""
    return UnexpectedStatusError(
        f"The {kind} {resource['id']} is {resource['status']}{why}",
        status=409,
        code="unexpected_status",
        details={kind: dict(resource)},
    )
