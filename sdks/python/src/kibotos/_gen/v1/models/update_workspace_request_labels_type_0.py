from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

T = TypeVar("T", bound="UpdateWorkspaceRequestLabelsType0")


class UpdateWorkspaceRequestLabelsType0(dict[str, None | str]):
    """Labels to change. Each value given replaces the stored one, labels not named stay, and a null value deletes the
    label.

    """

    def to_dict(self) -> dict[str, Any]:
        return dict(self)

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        return cls(src_dict)
