from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.create_volume_request_labels import CreateVolumeRequestLabels


T = TypeVar("T", bound="CreateVolumeRequest")


@_attrs_define
class CreateVolumeRequest:
    """Describes the volume to create.

    Attributes:
        size_gib (int): Size in GiB, at least 1. Example: 50.
        labels (CreateVolumeRequestLabels | Unset): Your own key-value pairs: at most 64. Keys have 1 to 63 lowercase
            letters, digits, `-`, `_` or `.`; values have at most 63 letters, digits, `-`, `_` or `.` and may be empty. Both
            start and end with a letter or digit.
        name (str | Unset): Display name. It does not have to be unique. Example: datasets.
        zone (str | Unset): Zone to create it in. Defaults to the default zone of the organization. Example: global-1.
    """

    size_gib: int
    labels: CreateVolumeRequestLabels | Unset = UNSET
    name: str | Unset = UNSET
    zone: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        size_gib = self.size_gib

        labels: dict[str, Any] | Unset = UNSET
        if not isinstance(self.labels, Unset):
            labels = self.labels.to_dict()

        name = self.name

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "size_gib": size_gib,
            }
        )
        if labels is not UNSET:
            field_dict["labels"] = labels
        if name is not UNSET:
            field_dict["name"] = name
        if zone is not UNSET:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.create_volume_request_labels import CreateVolumeRequestLabels  # noqa: PLC0415

        d = dict(src_dict)
        size_gib = d.pop("size_gib")

        _labels = d.pop("labels", UNSET)
        labels: CreateVolumeRequestLabels | Unset
        if isinstance(_labels, Unset):
            labels = UNSET
        else:
            labels = CreateVolumeRequestLabels.from_dict(_labels)

        name = d.pop("name", UNSET)

        zone = d.pop("zone", UNSET)

        create_volume_request = cls(
            size_gib=size_gib,
            labels=labels,
            name=name,
            zone=zone,
        )

        create_volume_request.additional_properties = d
        return create_volume_request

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
