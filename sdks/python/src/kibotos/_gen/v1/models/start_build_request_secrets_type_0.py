from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

T = TypeVar("T", bound="StartBuildRequestSecretsType0")


class StartBuildRequestSecretsType0(dict[str, str]):
    """Up to 32 secret values, by name, available to `RUN --mount=type=secret,id=NAME`. A value has a line of at least 4
    characters. Values are never returned. They are masked in the log line by line, except for lines of fewer than 4
    characters. With the passwords of `registry_logins`, they have at most 64 KiB together.

    """

    def to_dict(self) -> dict[str, Any]:
        return dict(self)

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        return cls(src_dict)
