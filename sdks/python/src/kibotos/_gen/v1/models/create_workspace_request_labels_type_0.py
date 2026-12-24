from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

T = TypeVar("T", bound="CreateWorkspaceRequestLabelsType0")


class CreateWorkspaceRequestLabelsType0(dict[str, str]):
    """Your own key-value pairs: at most 64. Keys have 1 to 63 lowercase letters, digits, `-`, `_` or `.`; values have at
    most 63 letters, digits, `-`, `_` or `.` and may be empty. Both start and end with a letter or digit.

    """

    def to_dict(self) -> dict[str, Any]:
        return dict(self)

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        return cls(src_dict)
