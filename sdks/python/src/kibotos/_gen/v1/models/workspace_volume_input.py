from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="WorkspaceVolumeInput")


@_attrs_define(kw_only=True)
class WorkspaceVolumeInput:
    """Binds an existing volume to a workspace in the same zone.

    Attributes:
        delete_with_workspace (bool | None): Whether deleting the workspace also deletes the volume and its data.
            Defaults to false. Example: False.
        id (str): Identifier of the volume. It must not be bound to another workspace. Example:
            vol_01jd8k3m9qv7x2n4p6r8t0w2y5.
        mount_path (None | str): Absolute path to mount the volume at. Defaults to `/data`. Paths of the volumes of one
            workspace must differ and must not be nested. Example: /data.
    """

    id: str
    delete_with_workspace: bool | None = None
    mount_path: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        delete_with_workspace: bool | None
        delete_with_workspace = self.delete_with_workspace

        id = self.id

        mount_path: None | str
        mount_path = self.mount_path

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "id": id,
            }
        )
        if delete_with_workspace is not None:
            field_dict["delete_with_workspace"] = delete_with_workspace
        if mount_path is not None:
            field_dict["mount_path"] = mount_path

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_delete_with_workspace(data: object) -> bool | None:
            if data is None:
                return data
            return cast(bool | None, data)

        delete_with_workspace = _parse_delete_with_workspace(
            d.pop("delete_with_workspace", None)
        )

        id = d.pop("id")

        def _parse_mount_path(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        mount_path = _parse_mount_path(d.pop("mount_path", None))

        workspace_volume_input = cls(
            delete_with_workspace=delete_with_workspace,
            id=id,
            mount_path=mount_path,
        )

        workspace_volume_input.additional_properties = d
        return workspace_volume_input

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
