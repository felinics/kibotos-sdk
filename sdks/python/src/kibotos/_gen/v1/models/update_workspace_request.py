from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.update_workspace_request_labels import UpdateWorkspaceRequestLabels
    from ..models.workspace_resources_input import WorkspaceResourcesInput


T = TypeVar("T", bound="UpdateWorkspaceRequest")


@_attrs_define
class UpdateWorkspaceRequest:
    """Fields to change. Fields you omit keep their value.

    Attributes:
        labels (UpdateWorkspaceRequestLabels | Unset): Labels to change. Each value given replaces the stored one,
            labels not named stay, and a null value deletes the label.
        name (None | str | Unset): New display name. Null removes the name; omit it to keep the current one.
        resources (WorkspaceResourcesInput | Unset): Compute resources to set. The zone may set upper limits.
    """

    labels: UpdateWorkspaceRequestLabels | Unset = UNSET
    name: None | str | Unset = UNSET
    resources: WorkspaceResourcesInput | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        labels: dict[str, Any] | Unset = UNSET
        if not isinstance(self.labels, Unset):
            labels = self.labels.to_dict()

        name: None | str | Unset
        if isinstance(self.name, Unset):
            name = UNSET
        else:
            name = self.name

        resources: dict[str, Any] | Unset = UNSET
        if not isinstance(self.resources, Unset):
            resources = self.resources.to_dict()

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update({})
        if labels is not UNSET:
            field_dict["labels"] = labels
        if name is not UNSET:
            field_dict["name"] = name
        if resources is not UNSET:
            field_dict["resources"] = resources

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.update_workspace_request_labels import (
            UpdateWorkspaceRequestLabels,  # noqa: PLC0415
        )
        from ..models.workspace_resources_input import WorkspaceResourcesInput  # noqa: PLC0415

        d = dict(src_dict)
        _labels = d.pop("labels", UNSET)
        labels: UpdateWorkspaceRequestLabels | Unset
        if isinstance(_labels, Unset):
            labels = UNSET
        else:
            labels = UpdateWorkspaceRequestLabels.from_dict(_labels)

        def _parse_name(data: object) -> None | str | Unset:
            if data is None:
                return data
            if isinstance(data, Unset):
                return data
            return cast(None | str | Unset, data)

        name = _parse_name(d.pop("name", UNSET))

        _resources = d.pop("resources", UNSET)
        resources: WorkspaceResourcesInput | Unset
        if isinstance(_resources, Unset):
            resources = UNSET
        else:
            resources = WorkspaceResourcesInput.from_dict(_resources)

        update_workspace_request = cls(
            labels=labels,
            name=name,
            resources=resources,
        )

        update_workspace_request.additional_properties = d
        return update_workspace_request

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
