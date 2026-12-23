from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

T = TypeVar("T", bound="PackTags")


class PackTags(dict[str, str]):
    """Tags of the Pack, each with the revision it points to. A workspace follows `latest` when it names neither a tag nor
    a revision.

    """

    def to_dict(self) -> dict[str, Any]:
        return dict(self)

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        return cls(src_dict)
