"""Waits until a resource has a status."""

from __future__ import annotations

from collections.abc import Callable
from typing import Any, TypeVar

from .._gen.v1.models.error_response import ErrorResponse
from .._wait import Wait
from ..errors import APIConnectionError, APIError
from ._io import sleep
from .http import AsyncHTTP

T = TypeVar("T")


async def wait_for(
    http: AsyncHTTP,
    wait: Wait,
    request: Callable[[int], dict[str, Any]],
    parse: Callable[..., T | ErrorResponse | None],
) -> T:
    """``request`` makes the request that waits for a number of seconds."""
    while True:
        seconds = wait.seconds()
        try:
            return await http.once(request(seconds), parse, timeout=wait.request_timeout(seconds))
        except (APIError, APIConnectionError) as error:
            delay = wait.failed(error)
        await sleep(delay)
