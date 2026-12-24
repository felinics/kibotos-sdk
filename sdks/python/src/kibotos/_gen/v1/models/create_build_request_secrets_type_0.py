from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

T = TypeVar("T", bound="CreateBuildRequestSecretsType0")


class CreateBuildRequestSecretsType0(dict[str, str]):
    """Secret values, by name, available to `RUN --mount=type=secret,id=NAME`. A value has at least 4 characters. Values
    are never returned, are masked in the log and are erased when the build ends.

    """

    def to_dict(self) -> dict[str, Any]:
        return dict(self)

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        return cls(src_dict)
