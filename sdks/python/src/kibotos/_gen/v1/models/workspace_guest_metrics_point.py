from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="WorkspaceGuestMetricsPoint")


@_attrs_define(kw_only=True)
class WorkspaceGuestMetricsPoint:
    """Usage in one step, measured inside the workspace. Each value is the highest one of the step.

    Attributes:
        cpu_count (int): Number of CPUs.
        cpu_used_percent (float): CPU usage across all CPUs, from 0 to 100.
        disk_total_bytes (int): Size of the root file system in bytes.
        disk_used_bytes (int): Used space of the root file system in bytes.
        memory_cache_bytes (int): Memory in bytes used to cache files.
        memory_total_bytes (int): Total memory in bytes.
        memory_used_bytes (int): Memory in bytes that is not available to new processes.
        time (datetime.datetime): Start of the step.
    """

    cpu_count: int
    cpu_used_percent: float
    disk_total_bytes: int
    disk_used_bytes: int
    memory_cache_bytes: int
    memory_total_bytes: int
    memory_used_bytes: int
    time: datetime.datetime
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        cpu_count = self.cpu_count

        cpu_used_percent = self.cpu_used_percent

        disk_total_bytes = self.disk_total_bytes

        disk_used_bytes = self.disk_used_bytes

        memory_cache_bytes = self.memory_cache_bytes

        memory_total_bytes = self.memory_total_bytes

        memory_used_bytes = self.memory_used_bytes

        time = self.time.isoformat()

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "cpu_count": cpu_count,
                "cpu_used_percent": cpu_used_percent,
                "disk_total_bytes": disk_total_bytes,
                "disk_used_bytes": disk_used_bytes,
                "memory_cache_bytes": memory_cache_bytes,
                "memory_total_bytes": memory_total_bytes,
                "memory_used_bytes": memory_used_bytes,
                "time": time,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        cpu_count = d.pop("cpu_count")

        cpu_used_percent = d.pop("cpu_used_percent")

        disk_total_bytes = d.pop("disk_total_bytes")

        disk_used_bytes = d.pop("disk_used_bytes")

        memory_cache_bytes = d.pop("memory_cache_bytes")

        memory_total_bytes = d.pop("memory_total_bytes")

        memory_used_bytes = d.pop("memory_used_bytes")

        time = datetime.datetime.fromisoformat(d.pop("time"))

        workspace_guest_metrics_point = cls(
            cpu_count=cpu_count,
            cpu_used_percent=cpu_used_percent,
            disk_total_bytes=disk_total_bytes,
            disk_used_bytes=disk_used_bytes,
            memory_cache_bytes=memory_cache_bytes,
            memory_total_bytes=memory_total_bytes,
            memory_used_bytes=memory_used_bytes,
            time=time,
        )

        workspace_guest_metrics_point.additional_properties = d
        return workspace_guest_metrics_point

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
