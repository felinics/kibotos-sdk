from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="BuildBaseImage")


@_attrs_define(kw_only=True)
class BuildBaseImage:
    """An image a build started from, as its registry resolved it.

    Attributes:
        digest (str): Digest the reference resolved to. Example:
            sha256:5f8c1b1e0d3c4a6e8b7f9a2d1c0b3e4f5a6978877665544332211000ffeeddcc.
        reference (str): Reference of the image. Example: docker.io/library/debian:13.
    """

    digest: str
    reference: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        digest = self.digest

        reference = self.reference

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "digest": digest,
                "reference": reference,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        digest = d.pop("digest")

        reference = d.pop("reference")

        build_base_image = cls(
            digest=digest,
            reference=reference,
        )

        build_base_image.additional_properties = d
        return build_base_image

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
