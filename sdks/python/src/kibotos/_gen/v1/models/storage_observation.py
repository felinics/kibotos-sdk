from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.storage_observation_target import (
    StorageObservationTarget,
    check_storage_observation_target,
)

T = TypeVar("T", bound="StorageObservation")


@_attrs_define(kw_only=True)
class StorageObservation:
    """A disk of a workspace that failed a read or write.

    Attributes:
        observed_at (datetime.datetime): When the failure was first recorded.
        target (StorageObservationTarget | str):
        volume_id (None | str): Volume that failed. Null unless `target` is `volume`.
    """

    observed_at: datetime.datetime
    target: StorageObservationTarget | str
    volume_id: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        observed_at = self.observed_at.isoformat()

        target: str
        if isinstance(self.target, str):
            target = self.target
        else:
            target = self.target

        volume_id: None | str
        volume_id = self.volume_id

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "observed_at": observed_at,
                "target": target,
            }
        )
        if volume_id is not None:
            field_dict["volume_id"] = volume_id

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        observed_at = datetime.datetime.fromisoformat(d.pop("observed_at"))

        def _parse_target(data: object) -> StorageObservationTarget | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                target_type_0 = check_storage_observation_target(data)

                return target_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(StorageObservationTarget | str, data)

        target = _parse_target(d.pop("target"))

        def _parse_volume_id(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        volume_id = _parse_volume_id(d.pop("volume_id", None))

        storage_observation = cls(
            observed_at=observed_at,
            target=target,
            volume_id=volume_id,
        )

        storage_observation.additional_properties = d
        return storage_observation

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
