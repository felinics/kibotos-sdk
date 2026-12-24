from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

T = TypeVar("T", bound="APIErrorBodyDetails")


class APIErrorBodyDetails(dict[str, Any]):
    """More information, depending on `code`: for example `field` for an invalid field, `required_scope` for a missing
    permission, or `current_status` for a state that does not allow the request. Empty when there is none.

    """

    def to_dict(self) -> dict[str, Any]:
        return dict(self)

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        return cls(src_dict)
