from __future__ import annotations

from collections.abc import Callable
from concurrent.futures import ThreadPoolExecutor
from typing import Any

from kibotos import Kibotos, Workspace

from ..fake import WORKSPACE_ID, Fake


def client_for(fake: Fake, **options: Any) -> Kibotos:
    return Kibotos(
        **{
            "api_key": "kb_test",
            "base_url": fake.url,
            "initial_backoff": 0.001,
            "max_backoff": 0.01,
            **options,
        }
    )


def workspace_for(fake: Fake, **options: Any) -> Workspace:
    return client_for(fake, **options).workspaces.ref(WORKSPACE_ID)


def together(*calls: Callable[[], Any]) -> list[Any]:
    """Runs functions at the same time."""
    with ThreadPoolExecutor(len(calls)) as pool:
        return [future.result() for future in [pool.submit(call) for call in calls]]


def elsewhere(function: Callable[..., Any], *arguments: Any) -> Any:
    return function(*arguments)
