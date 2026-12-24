from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.workspace_volume_input import WorkspaceVolumeInput


T = TypeVar("T", bound="SetWorkspaceVolumesRequest")


@_attrs_define(kw_only=True)
class SetWorkspaceVolumesRequest:
    """The complete list of volumes to bind to a workspace.

    Attributes:
        volumes (list[WorkspaceVolumeInput]): Volumes to bind, at most four. Volumes you leave out are unbound and keep
            their data; an empty array unbinds all.
    """

    volumes: list[WorkspaceVolumeInput]
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        volumes = []
        for volumes_item_data in self.volumes:
            volumes_item = volumes_item_data.to_dict()
            volumes.append(volumes_item)

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "volumes": volumes,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.workspace_volume_input import (
            WorkspaceVolumeInput,  # noqa: PLC0415
        )

        d = dict(src_dict)
        volumes = []
        _volumes = d.pop("volumes")
        for volumes_item_data in _volumes:
            volumes_item = WorkspaceVolumeInput.from_dict(volumes_item_data)

            volumes.append(volumes_item)

        set_workspace_volumes_request = cls(
            volumes=volumes,
        )

        set_workspace_volumes_request.additional_properties = d
        return set_workspace_volumes_request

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
