from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

T = TypeVar("T", bound="BuildSourceBuildArgsInput")


class BuildSourceBuildArgsInput(dict[str, str]):
    """Values of `ARG` instructions, at most 128. Names and values have at most 32 KiB together. They stay visible in the
    image, so pass secret values in `secrets` when you start the build instead. Only for an archive.

    """

    def to_dict(self) -> dict[str, Any]:
        return dict(self)

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        return cls(src_dict)
