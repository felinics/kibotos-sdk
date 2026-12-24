from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.volume_status import VolumeStatus, check_volume_status

if TYPE_CHECKING:
    from ..models.failure import Failure
    from ..models.volume_labels import VolumeLabels


T = TypeVar("T", bound="Volume")


@_attrs_define(kw_only=True)
class Volume:
    """Persistent storage that outlives the workspaces it is bound to.

    Attributes:
        created_at (datetime.datetime): When the volume was created.
        failure (Failure | None): Why the volume failed. Null unless `status` is `failed` or `lost`.
        id (str): Identifier of the volume. Example: vol_01jd8k3m9qv7x2n4p6r8t0w2y5.
        labels (VolumeLabels): Your own key-value pairs, for filtering and bookkeeping. At most 64.
        name (None | str): Display name. It does not have to be unique. Null when not set. Example: datasets.
        size_gib (int): Size in GiB. During a resize this is the old size until the new one is available. Example: 50.
        status (str | VolumeStatus):
        updated_at (datetime.datetime): When the volume last changed.
        workspace_id (None | str): Workspace the volume is bound to, running or not. Null when it is free.
        zone (str): Zone the volume is in. Only workspaces in this zone can use it. Example: global-1.
    """

    created_at: datetime.datetime
    id: str
    labels: VolumeLabels
    size_gib: int
    status: str | VolumeStatus
    updated_at: datetime.datetime
    zone: str
    failure: Failure | None = None
    name: None | str = None
    workspace_id: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.failure import Failure  # noqa: PLC0415

        created_at = self.created_at.isoformat()

        failure: dict[str, Any] | None
        if isinstance(self.failure, Failure):
            failure = self.failure.to_dict()
        else:
            failure = self.failure

        id = self.id

        labels = self.labels.to_dict()

        name: None | str
        name = self.name

        size_gib = self.size_gib

        status: str
        if isinstance(self.status, str):
            status = self.status
        else:
            status = self.status

        updated_at = self.updated_at.isoformat()

        workspace_id: None | str
        workspace_id = self.workspace_id

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "created_at": created_at,
                "id": id,
                "labels": labels,
                "size_gib": size_gib,
                "status": status,
                "updated_at": updated_at,
                "zone": zone,
            }
        )
        if failure is not None:
            field_dict["failure"] = failure
        if name is not None:
            field_dict["name"] = name
        if workspace_id is not None:
            field_dict["workspace_id"] = workspace_id

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.failure import Failure  # noqa: PLC0415
        from ..models.volume_labels import VolumeLabels  # noqa: PLC0415

        d = dict(src_dict)
        created_at = datetime.datetime.fromisoformat(d.pop("created_at"))

        def _parse_failure(data: object) -> Failure | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                failure_type_0 = Failure.from_dict(data)

                return failure_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(Failure | None, data)

        failure = _parse_failure(d.pop("failure", None))

        id = d.pop("id")

        labels = VolumeLabels.from_dict(d.pop("labels"))

        def _parse_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        name = _parse_name(d.pop("name", None))

        size_gib = d.pop("size_gib")

        def _parse_status(data: object) -> str | VolumeStatus:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                status_type_0 = check_volume_status(data)

                return status_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(str | VolumeStatus, data)

        status = _parse_status(d.pop("status"))

        updated_at = datetime.datetime.fromisoformat(d.pop("updated_at"))

        def _parse_workspace_id(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        workspace_id = _parse_workspace_id(d.pop("workspace_id", None))

        zone = d.pop("zone")

        volume = cls(
            created_at=created_at,
            failure=failure,
            id=id,
            labels=labels,
            name=name,
            size_gib=size_gib,
            status=status,
            updated_at=updated_at,
            workspace_id=workspace_id,
            zone=zone,
        )

        volume.additional_properties = d
        return volume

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
