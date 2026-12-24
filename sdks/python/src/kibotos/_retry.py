"""When to send a request again. No I/O."""

from __future__ import annotations

import random
import time
from collections.abc import Callable

from ._config import Config
from ._failures import can_retry
from .errors import APIError


class Deadline:
    """A limit for an operation that consists of several requests."""

    def __init__(self, seconds: float) -> None:
        self.at = time.monotonic() + seconds

    @property
    def remaining(self) -> float:
        return self.at - time.monotonic()


class Retries:
    """The attempts of one call."""

    def __init__(
        self,
        config: Config,
        *,
        allowed: Callable[[BaseException], bool] = can_retry,
    ) -> None:
        self._config = config
        self._allowed = allowed
        self.failures = 0

    def delay(self, error: BaseException) -> float | None:
        """The seconds to sleep before the next attempt, or None to give up."""
        if self.failures >= self._config.max_retries or not self._allowed(error):
            return None
        wait = error.retry_after if isinstance(error, APIError) else None
        if wait is None:
            ceiling = min(self._config.max_backoff, self._config.initial_backoff * 2**self.failures)
            wait = ceiling * random.uniform(0.5, 1.0)
        self.failures += 1
        return wait
