from __future__ import annotations

import asyncio
from collections.abc import Callable
from typing import Any

from kibotos import AsyncKibotos


def new_client(**options: Any) -> AsyncKibotos:
    return AsyncKibotos(**options)


async def elsewhere(function: Callable[..., Any], *arguments: Any) -> Any:
    """Runs a blocking function without holding up the event loop."""
    return await asyncio.to_thread(function, *arguments)


async def pause(seconds: float) -> None:
    await asyncio.sleep(seconds)
