from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

T = TypeVar("T", bound="WorkspaceTemplateInput")


@_attrs_define
class WorkspaceTemplateInput:
    """Selects a template revision by tag or by its identifier. With neither, the `latest` tag is used.

    Attributes:
        id (str): Identifier of a platform template, or of an organization template in the same zone as the workspace.
            Example: python-3.12.
        revision (str | Unset): Exact revision to use. It cannot be combined with `tag`. Example: r42.
        tag (str | Unset): Tag to resolve now, once. It cannot be combined with `revision`. Defaults to `latest`.
    """

    id: str
    revision: str | Unset = UNSET
    tag: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        id = self.id

        revision = self.revision

        tag = self.tag

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "id": id,
            }
        )
        if revision is not UNSET:
            field_dict["revision"] = revision
        if tag is not UNSET:
            field_dict["tag"] = tag

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        id = d.pop("id")

        revision = d.pop("revision", UNSET)

        tag = d.pop("tag", UNSET)

        workspace_template_input = cls(
            id=id,
            revision=revision,
            tag=tag,
        )

        workspace_template_input.additional_properties = d
        return workspace_template_input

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
