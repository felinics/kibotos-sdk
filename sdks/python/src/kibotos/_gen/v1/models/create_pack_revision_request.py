from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

T = TypeVar("T", bound="CreatePackRevisionRequest")


@_attrs_define
class CreatePackRevisionRequest:
    """Describes a new revision of a Pack. Push the image first.

    Attributes:
        digest (str): Digest of the pushed image manifest or index, as `sha256:` and 64 lowercase hexadecimal digits.
        repository (str): Path of the image repository in the zone's registry, as `<repository_prefix>/<repository>`
            from the registry credential.
        description (str | Unset): New description of the Pack, at most 1024 characters. Omit it or leave it empty to
            keep the current one.
        display_name (str | Unset): New name of the Pack, at most 63 characters. Omit it or leave it empty to keep the
            current one.
        tags (list[str] | Unset): Tags to point at the new revision. `latest` is added when the Pack does not have it
            yet.
    """

    digest: str
    repository: str
    description: str | Unset = UNSET
    display_name: str | Unset = UNSET
    tags: list[str] | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        digest = self.digest

        repository = self.repository

        description = self.description

        display_name = self.display_name

        tags: list[str] | Unset = UNSET
        if not isinstance(self.tags, Unset):
            tags = self.tags

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "digest": digest,
                "repository": repository,
            }
        )
        if description is not UNSET:
            field_dict["description"] = description
        if display_name is not UNSET:
            field_dict["display_name"] = display_name
        if tags is not UNSET:
            field_dict["tags"] = tags

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        digest = d.pop("digest")

        repository = d.pop("repository")

        description = d.pop("description", UNSET)

        display_name = d.pop("display_name", UNSET)

        tags = cast(list[str], d.pop("tags", UNSET))

        create_pack_revision_request = cls(
            digest=digest,
            repository=repository,
            description=description,
            display_name=display_name,
            tags=tags,
        )

        create_pack_revision_request.additional_properties = d
        return create_pack_revision_request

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
