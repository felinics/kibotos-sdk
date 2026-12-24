from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="PutResult")


@_attrs_define(kw_only=True)
class PutResult:
    """The body of a successful whole-file PUT, and of the request that
    completes a resumable upload. Compare the size and digest with what
    was sent.

        Attributes:
            path (str): The cleaned absolute path written.
            size_bytes (int): The number of bytes written.
            sha256 (str): The SHA-256 digest of the bytes written, in lowercase hexadecimal.
    """

    path: str
    size_bytes: int
    sha256: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        path = self.path

        size_bytes = self.size_bytes

        sha256 = self.sha256

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "path": path,
                "size_bytes": size_bytes,
                "sha256": sha256,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        path = d.pop("path")

        size_bytes = d.pop("size_bytes")

        sha256 = d.pop("sha256")

        put_result = cls(
            path=path,
            size_bytes=size_bytes,
            sha256=sha256,
        )

        put_result.additional_properties = d
        return put_result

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
