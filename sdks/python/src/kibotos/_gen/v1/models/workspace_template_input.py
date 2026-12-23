from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="WorkspaceTemplateInput")


@_attrs_define(kw_only=True)
class WorkspaceTemplateInput:
    """Selects a template revision by tag or by its identifier. With neither, the `latest` tag is used.

    Attributes:
        id (str): Identifier of a platform template, or of an organization template in the same zone as the workspace.
            Example: python-3.12.
        revision (None | str): Exact revision to use. It cannot be combined with `tag`. Example: r42.
        tag (None | str): Tag to resolve now, once. It cannot be combined with `revision`. Defaults to `latest`.
    """

    id: str
    revision: None | str = None
    tag: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        id = self.id

        revision: None | str
        revision = self.revision

        tag: None | str
        tag = self.tag

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "id": id,
            }
        )
        if revision is not None:
            field_dict["revision"] = revision
        if tag is not None:
            field_dict["tag"] = tag

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        id = d.pop("id")

        def _parse_revision(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        revision = _parse_revision(d.pop("revision", None))

        def _parse_tag(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        tag = _parse_tag(d.pop("tag", None))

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
