from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

T = TypeVar("T", bound="WorkspaceLabels")


class WorkspaceLabels(dict[str, str]):
    """Your own key-value pairs, for filtering and bookkeeping. At most 64."""

    def to_dict(self) -> dict[str, Any]:
        return dict(self)

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        return cls(src_dict)
