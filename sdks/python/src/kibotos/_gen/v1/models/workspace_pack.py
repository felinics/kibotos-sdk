from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="WorkspacePack")


@_attrs_define(kw_only=True)
class WorkspacePack:
    """A Pack bound to a workspace.

    Attributes:
        id (str): Identifier of the Pack.
        provided_capabilities (list[str]): Capabilities the Pack adds to a workspace, such as `desktop.v1` for a desktop
            environment.
        revision (str): Revision the next start mounts. A start requested through the API first updates it to the one
            `tag` points to.
        tag (None | str): Tag the workspace follows. Null when it is fixed to `revision`.
    """

    id: str
    provided_capabilities: list[str]
    revision: str
    tag: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        id = self.id

        provided_capabilities = self.provided_capabilities

        revision = self.revision

        tag: None | str
        tag = self.tag

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "id": id,
                "provided_capabilities": provided_capabilities,
                "revision": revision,
            }
        )
        if tag is not None:
            field_dict["tag"] = tag

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        id = d.pop("id")

        provided_capabilities = cast(list[str], d.pop("provided_capabilities"))

        revision = d.pop("revision")

        def _parse_tag(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        tag = _parse_tag(d.pop("tag", None))

        workspace_pack = cls(
            id=id,
            provided_capabilities=provided_capabilities,
            revision=revision,
            tag=tag,
        )

        workspace_pack.additional_properties = d
        return workspace_pack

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
