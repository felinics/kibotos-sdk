from __future__ import annotations

import time
from collections.abc import Callable
from typing import Any

from kibotos import Kibotos


def new_client(**options: Any) -> Kibotos:
    return Kibotos(**options)


def elsewhere(function: Callable[..., Any], *arguments: Any) -> Any:
    return function(*arguments)


def pause(seconds: float) -> None:
    time.sleep(seconds)
