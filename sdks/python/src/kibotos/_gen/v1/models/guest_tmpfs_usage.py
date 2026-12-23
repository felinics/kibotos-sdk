from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="GuestTmpfsUsage")


@_attrs_define(kw_only=True)
class GuestTmpfsUsage:
    """Usage of a file system kept in memory. Its files count towards the memory of the workspace.

    Attributes:
        path (str): Path the file system is mounted at.
        size_bytes (int): Largest size in bytes the file system can reach.
        used_bytes (int): Used space in bytes.
    """

    path: str
    size_bytes: int
    used_bytes: int
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        path = self.path

        size_bytes = self.size_bytes

        used_bytes = self.used_bytes

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "path": path,
                "size_bytes": size_bytes,
                "used_bytes": used_bytes,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        path = d.pop("path")

        size_bytes = d.pop("size_bytes")

        used_bytes = d.pop("used_bytes")

        guest_tmpfs_usage = cls(
            path=path,
            size_bytes=size_bytes,
            used_bytes=used_bytes,
        )

        guest_tmpfs_usage.additional_properties = d
        return guest_tmpfs_usage

    @property
    def additional_keys(self) -> list[str]:
        return list(self.additional_properties.keys())

    def __getitem__(self, key: str) -> Any:
        return self.additional_properties[key]

    def __setitem__(self, key: str, value: Any) -> None:
        self.additional_properties[key] = value

    def __delitem__(self, key: str) -> None:
        del self.additional_properties[key]

    def __contains__(self, key: str) -> bool:
        return key in self.additional_properties
