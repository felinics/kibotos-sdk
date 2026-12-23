from __future__ import annotations

import asyncio
from collections.abc import Awaitable, Callable
from typing import Any

from kibotos import AsyncKibotos, AsyncWorkspace

from ..fake import WORKSPACE_ID, Fake


def client_for(fake: Fake, **options: Any) -> AsyncKibotos:
    return AsyncKibotos(
        **{
            "api_key": "kb_test",
            "base_url": fake.url,
            "initial_backoff": 0.001,
            "max_backoff": 0.01,
            **options,
        }
    )


def workspace_for(fake: Fake, **options: Any) -> AsyncWorkspace:
    return client_for(fake, **options).workspaces.ref(WORKSPACE_ID)


async def together(*calls: Callable[[], Awaitable[Any]]) -> list[Any]:
    """Runs functions at the same time."""
    return await asyncio.gather(*(call() for call in calls))


async def elsewhere(function: Callable[..., Any], *arguments: Any) -> Any:
    """Runs a blocking function without holding up the event loop."""
    return await asyncio.to_thread(function, *arguments)
