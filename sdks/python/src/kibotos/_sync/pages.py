# Written by scripts/sync.py from _async/pages.py. DO NOT EDIT.
"""Lists that consist of pages."""

from __future__ import annotations

from collections.abc import Callable, Iterator
from typing import Generic, TypeVar

from .._failures import invalid_response
from .._pages import Page

T = TypeVar("T")


class Items(Generic[T]):
    """The items of all pages. Iterate over it; a page is requested when it is needed."""

    def __init__(self, fetch: Callable[[str | None], Page[T]]) -> None:
        self._fetch = fetch
        self.unavailable_zones: list[str] = []
        """Zones that did not answer so far. Their items are missing."""

    def __iter__(self) -> Iterator[T]:
        token: str | None = None
        used: set[str] = set()
        while True:
            page = self._fetch(token)
            for zone in page.unavailable_zones:
                if zone not in self.unavailable_zones:
                    self.unavailable_zones.append(zone)
            for item in page:
                yield item
            token = page.next_page_token
            if not token:
                return
            if token in used:
                raise invalid_response(200, {}, "a page token came a second time")
            used.add(token)
