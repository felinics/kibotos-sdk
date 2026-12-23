from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

T = TypeVar("T", bound="CreateTemplateRevisionRequest")


@_attrs_define
class CreateTemplateRevisionRequest:
    """
    Attributes:
        digest (str):
        repository (str):
        description (str | Unset):
        display_name (str | Unset):
        shell (str | Unset):
        tags (list[str] | Unset):
        user (str | Unset):
    """

    digest: str
    repository: str
    description: str | Unset = UNSET
    display_name: str | Unset = UNSET
    shell: str | Unset = UNSET
    tags: list[str] | Unset = UNSET
    user: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        digest = self.digest

        repository = self.repository

        description = self.description

        display_name = self.display_name

        shell = self.shell

        tags: list[str] | Unset = UNSET
        if not isinstance(self.tags, Unset):
            tags = self.tags

        user = self.user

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
        if shell is not UNSET:
            field_dict["shell"] = shell
        if tags is not UNSET:
            field_dict["tags"] = tags
        if user is not UNSET:
            field_dict["user"] = user

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        digest = d.pop("digest")

        repository = d.pop("repository")

        description = d.pop("description", UNSET)

        display_name = d.pop("display_name", UNSET)

        shell = d.pop("shell", UNSET)

        tags = cast(list[str], d.pop("tags", UNSET))

        user = d.pop("user", UNSET)

        create_template_revision_request = cls(
            digest=digest,
            repository=repository,
            description=description,
            display_name=display_name,
            shell=shell,
            tags=tags,
            user=user,
        )

        create_template_revision_request.additional_properties = d
        return create_template_revision_request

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
