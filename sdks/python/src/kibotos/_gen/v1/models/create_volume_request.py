from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.create_volume_request_labels_type_0 import (
        CreateVolumeRequestLabelsType0,
    )


T = TypeVar("T", bound="CreateVolumeRequest")


@_attrs_define(kw_only=True)
class CreateVolumeRequest:
    """Describes the volume to create.

    Attributes:
        labels (CreateVolumeRequestLabelsType0 | None): Your own key-value pairs: at most 64. Keys have 1 to 63
            lowercase letters, digits, `-`, `_` or `.`; values have at most 63 letters, digits, `-`, `_` or `.` and may be
            empty. Both start and end with a letter or digit.
        name (None | str): Display name. It does not have to be unique. Example: datasets.
        size_gib (int): Size in GiB, at least 1. Example: 50.
        zone (None | str): Zone to create it in. Defaults to the default zone of the organization. Example: global-1.
    """

    size_gib: int
    labels: CreateVolumeRequestLabelsType0 | None = None
    name: None | str = None
    zone: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.create_volume_request_labels_type_0 import (
            CreateVolumeRequestLabelsType0,  # noqa: PLC0415
        )

        labels: dict[str, Any] | None
        if isinstance(self.labels, CreateVolumeRequestLabelsType0):
            labels = self.labels.to_dict()
        else:
            labels = self.labels

        name: None | str
        name = self.name

        size_gib = self.size_gib

        zone: None | str
        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "size_gib": size_gib,
            }
        )
        if labels is not None:
            field_dict["labels"] = labels
        if name is not None:
            field_dict["name"] = name
        if zone is not None:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.create_volume_request_labels_type_0 import (
            CreateVolumeRequestLabelsType0,  # noqa: PLC0415
        )

        d = dict(src_dict)

        def _parse_labels(data: object) -> CreateVolumeRequestLabelsType0 | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                labels_type_0 = CreateVolumeRequestLabelsType0.from_dict(data)

                return labels_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(CreateVolumeRequestLabelsType0 | None, data)

        labels = _parse_labels(d.pop("labels", None))

        def _parse_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        name = _parse_name(d.pop("name", None))

        size_gib = d.pop("size_gib")

        def _parse_zone(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        zone = _parse_zone(d.pop("zone", None))

        create_volume_request = cls(
            labels=labels,
            name=name,
            size_gib=size_gib,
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
