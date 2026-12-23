from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.update_resolver_request_labels_type_0 import (
        UpdateResolverRequestLabelsType0,
    )


T = TypeVar("T", bound="UpdateResolverRequest")


@_attrs_define(kw_only=True)
class UpdateResolverRequest:
    """Fields to change. Fields you omit keep their value.

    Attributes:
        labels (None | UpdateResolverRequestLabelsType0): Labels to change. Each value given replaces the stored one,
            labels not named stay, and a null value deletes the label.
        name (None | str | Unset): New display name. Null removes the name; omit it to keep the current one.
    """

    labels: None | UpdateResolverRequestLabelsType0 = None
    name: None | str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.update_resolver_request_labels_type_0 import (
            UpdateResolverRequestLabelsType0,  # noqa: PLC0415
        )

        labels: dict[str, Any] | None
        if isinstance(self.labels, UpdateResolverRequestLabelsType0):
            labels = self.labels.to_dict()
        else:
            labels = self.labels

        name: None | str | Unset
        if isinstance(self.name, Unset):
            name = UNSET
        else:
            name = self.name

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update({})
        if labels is not None:
            field_dict["labels"] = labels
        if name is not UNSET:
            field_dict["name"] = name

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.update_resolver_request_labels_type_0 import (
            UpdateResolverRequestLabelsType0,  # noqa: PLC0415
        )

        d = dict(src_dict)

        def _parse_labels(data: object) -> None | UpdateResolverRequestLabelsType0:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                labels_type_0 = UpdateResolverRequestLabelsType0.from_dict(data)

                return labels_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | UpdateResolverRequestLabelsType0, data)

        labels = _parse_labels(d.pop("labels", None))

        def _parse_name(data: object) -> None | str | Unset:
            if data is None:
                return data
            if isinstance(data, Unset):
                return data
            return cast(None | str | Unset, data)

        name = _parse_name(d.pop("name", UNSET))

        update_resolver_request = cls(
            labels=labels,
            name=name,
        )

        update_resolver_request.additional_properties = d
        return update_resolver_request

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
