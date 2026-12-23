from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

T = TypeVar("T", bound="CreatePackRequest")


@_attrs_define
class CreatePackRequest:
    """
    Attributes:
        description (str):
        digest (str):
        display_name (str):
        repository (str):
        tags (list[str] | Unset):
        zone (str | Unset):
    """

    description: str
    digest: str
    display_name: str
    repository: str
    tags: list[str] | Unset = UNSET
    zone: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        description = self.description

        digest = self.digest

        display_name = self.display_name

        repository = self.repository

        tags: list[str] | Unset = UNSET
        if not isinstance(self.tags, Unset):
            tags = self.tags

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "description": description,
                "digest": digest,
                "display_name": display_name,
                "repository": repository,
            }
        )
        if tags is not UNSET:
            field_dict["tags"] = tags
        if zone is not UNSET:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        description = d.pop("description")

        digest = d.pop("digest")

        display_name = d.pop("display_name")

        repository = d.pop("repository")

        tags = cast(list[str], d.pop("tags", UNSET))

        zone = d.pop("zone", UNSET)

        create_pack_request = cls(
            description=description,
            digest=digest,
            display_name=display_name,
            repository=repository,
            tags=tags,
            zone=zone,
        )

        create_pack_request.additional_properties = d
        return create_pack_request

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
