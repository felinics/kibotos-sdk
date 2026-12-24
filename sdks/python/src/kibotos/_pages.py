"""What list methods return."""

from __future__ import annotations

from collections.abc import Iterator
from dataclasses import dataclass, field
from typing import Generic, TypeVar

T = TypeVar("T")


@dataclass(frozen=True)
class Page(Generic[T]):
    """One page of a list. Iterate over it, or use ``iterate()`` to get the items of all pages."""

    data: list[T]
    next_page_token: str | None = None
    """Pass it as ``page_token`` to get the next page. None on the last page."""
    unavailable_zones: list[str] = field(default_factory=list)
    """Zones that did not answer. Their items are missing."""

    def __iter__(self) -> Iterator[T]:
        return iter(self.data)

    def __len__(self) -> int:
        return len(self.data)
