from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.workspace_guest_metrics_point import WorkspaceGuestMetricsPoint
    from ..models.workspace_host_metrics_point import WorkspaceHostMetricsPoint


T = TypeVar("T", bound="WorkspaceMetrics")


@_attrs_define(kw_only=True)
class WorkspaceMetrics:
    """Resource usage of a workspace over time, in steps of equal length. Either series can lack any step.

    Attributes:
        earliest_time (datetime.datetime | None): Earliest time for which measurements are still kept. Null when there
            are none.
        guest (list[WorkspaceGuestMetricsPoint]): Usage measured inside the workspace, in ascending order. It has no
            points while the workspace does not respond.
        host (list[WorkspaceHostMetricsPoint]): Usage measured from outside the workspace, in ascending order. Nothing
            in the workspace can change it.
        step_seconds (int): Length of a step in seconds. It follows from the length of the requested range, from 5
            seconds for less than an hour to 900 seconds for a week or more.
    """

    guest: list[WorkspaceGuestMetricsPoint]
    host: list[WorkspaceHostMetricsPoint]
    step_seconds: int
    earliest_time: datetime.datetime | None = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        earliest_time: None | str
        if isinstance(self.earliest_time, datetime.datetime):
            earliest_time = self.earliest_time.isoformat()
        else:
            earliest_time = self.earliest_time

        guest = []
        for guest_item_data in self.guest:
            guest_item = guest_item_data.to_dict()
            guest.append(guest_item)

        host = []
        for host_item_data in self.host:
            host_item = host_item_data.to_dict()
            host.append(host_item)

        step_seconds = self.step_seconds

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "guest": guest,
                "host": host,
                "step_seconds": step_seconds,
            }
        )
        if earliest_time is not None:
            field_dict["earliest_time"] = earliest_time

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.workspace_guest_metrics_point import (
            WorkspaceGuestMetricsPoint,  # noqa: PLC0415
        )
        from ..models.workspace_host_metrics_point import (
            WorkspaceHostMetricsPoint,  # noqa: PLC0415
        )

        d = dict(src_dict)

        def _parse_earliest_time(data: object) -> datetime.datetime | None:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                earliest_time_type_0 = datetime.datetime.fromisoformat(data)

                return earliest_time_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(datetime.datetime | None, data)

        earliest_time = _parse_earliest_time(d.pop("earliest_time", None))

        guest = []
        _guest = d.pop("guest")
        for guest_item_data in _guest:
            guest_item = WorkspaceGuestMetricsPoint.from_dict(guest_item_data)

            guest.append(guest_item)

        host = []
        _host = d.pop("host")
        for host_item_data in _host:
            host_item = WorkspaceHostMetricsPoint.from_dict(host_item_data)

            host.append(host_item)

        step_seconds = d.pop("step_seconds")

        workspace_metrics = cls(
            earliest_time=earliest_time,
            guest=guest,
            host=host,
            step_seconds=step_seconds,
        )

        workspace_metrics.additional_properties = d
        return workspace_metrics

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
