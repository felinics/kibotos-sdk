from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="WorkspaceVolume")


@_attrs_define(kw_only=True)
class WorkspaceVolume:
    """
    Attributes:
        delete_with_workspace (bool):  Example: False.
        id (str):  Example: vol_01jd8k3m9qv7x2n4p6r8t0w2y5.
        mount_path (str):  Example: /data.
    """

    delete_with_workspace: bool
    id: str
    mount_path: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        delete_with_workspace = self.delete_with_workspace

        id = self.id

        mount_path = self.mount_path

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "delete_with_workspace": delete_with_workspace,
                "id": id,
                "mount_path": mount_path,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        delete_with_workspace = d.pop("delete_with_workspace")

        id = d.pop("id")

        mount_path = d.pop("mount_path")

        workspace_volume = cls(
            delete_with_workspace=delete_with_workspace,
            id=id,
            mount_path=mount_path,
        )

        workspace_volume.additional_properties = d
        return workspace_volume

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
