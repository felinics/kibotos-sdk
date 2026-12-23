from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

T = TypeVar("T", bound="WorkspaceHostMetricsPoint")


@_attrs_define
class WorkspaceHostMetricsPoint:
    """Usage in one step, measured from outside the workspace. Only `time` is always present.

    Attributes:
        time (datetime.datetime): Start of the step.
        cpu_cores (float | Unset): CPU time used per second, averaged over the step: 1.5 means one and a half cores were
            busy. Absent when not measured in this step.
        cpu_pressure_some_ratio (float | Unset): Share of the time, from 0 to 1, in which some tasks were waiting for
            CPU. Absent when not measured in this step.
        io_pressure_full_ratio (float | Unset): Share of the time, from 0 to 1, in which all tasks were waiting for disk
            reads and writes. Absent when not measured in this step.
        io_pressure_some_ratio (float | Unset): Share of the time, from 0 to 1, in which some tasks were waiting for
            disk reads and writes. Absent when not measured in this step.
        memory_bytes (int | Unset): Highest amount of memory in use during the step, in bytes. It includes the file
            cache of the workspace. Absent when not measured in this step.
        memory_pressure_full_ratio (float | Unset): Share of the time, from 0 to 1, in which all tasks were waiting for
            memory. Absent when not measured in this step.
        memory_pressure_some_ratio (float | Unset): Share of the time, from 0 to 1, in which some tasks were waiting for
            memory. Absent when not measured in this step.
        network_receive_bytes_per_second (float | Unset): Bytes received per second, averaged over the step. Absent when
            not measured in this step.
        network_receive_dropped_per_second (float | Unset): Incoming packets dropped per second, averaged over the step.
            Absent when not measured in this step.
        network_receive_packets_per_second (float | Unset): Packets received per second, averaged over the step. Absent
            when not measured in this step.
        network_transmit_bytes_per_second (float | Unset): Bytes sent per second, averaged over the step. Absent when
            not measured in this step.
        network_transmit_dropped_per_second (float | Unset): Outgoing packets dropped per second, averaged over the
            step. Absent when not measured in this step.
        network_transmit_packets_per_second (float | Unset): Packets sent per second, averaged over the step. Absent
            when not measured in this step.
    """

    time: datetime.datetime
    cpu_cores: float | Unset = UNSET
    cpu_pressure_some_ratio: float | Unset = UNSET
    io_pressure_full_ratio: float | Unset = UNSET
    io_pressure_some_ratio: float | Unset = UNSET
    memory_bytes: int | Unset = UNSET
    memory_pressure_full_ratio: float | Unset = UNSET
    memory_pressure_some_ratio: float | Unset = UNSET
    network_receive_bytes_per_second: float | Unset = UNSET
    network_receive_dropped_per_second: float | Unset = UNSET
    network_receive_packets_per_second: float | Unset = UNSET
    network_transmit_bytes_per_second: float | Unset = UNSET
    network_transmit_dropped_per_second: float | Unset = UNSET
    network_transmit_packets_per_second: float | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        time = self.time.isoformat()

        cpu_cores = self.cpu_cores

        cpu_pressure_some_ratio = self.cpu_pressure_some_ratio

        io_pressure_full_ratio = self.io_pressure_full_ratio

        io_pressure_some_ratio = self.io_pressure_some_ratio

        memory_bytes = self.memory_bytes

        memory_pressure_full_ratio = self.memory_pressure_full_ratio

        memory_pressure_some_ratio = self.memory_pressure_some_ratio

        network_receive_bytes_per_second = self.network_receive_bytes_per_second

        network_receive_dropped_per_second = self.network_receive_dropped_per_second

        network_receive_packets_per_second = self.network_receive_packets_per_second

        network_transmit_bytes_per_second = self.network_transmit_bytes_per_second

        network_transmit_dropped_per_second = self.network_transmit_dropped_per_second

        network_transmit_packets_per_second = self.network_transmit_packets_per_second

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "time": time,
            }
        )
        if cpu_cores is not UNSET:
            field_dict["cpu_cores"] = cpu_cores
        if cpu_pressure_some_ratio is not UNSET:
            field_dict["cpu_pressure_some_ratio"] = cpu_pressure_some_ratio
        if io_pressure_full_ratio is not UNSET:
            field_dict["io_pressure_full_ratio"] = io_pressure_full_ratio
        if io_pressure_some_ratio is not UNSET:
            field_dict["io_pressure_some_ratio"] = io_pressure_some_ratio
        if memory_bytes is not UNSET:
            field_dict["memory_bytes"] = memory_bytes
        if memory_pressure_full_ratio is not UNSET:
            field_dict["memory_pressure_full_ratio"] = memory_pressure_full_ratio
        if memory_pressure_some_ratio is not UNSET:
            field_dict["memory_pressure_some_ratio"] = memory_pressure_some_ratio
        if network_receive_bytes_per_second is not UNSET:
            field_dict["network_receive_bytes_per_second"] = network_receive_bytes_per_second
        if network_receive_dropped_per_second is not UNSET:
            field_dict["network_receive_dropped_per_second"] = network_receive_dropped_per_second
        if network_receive_packets_per_second is not UNSET:
            field_dict["network_receive_packets_per_second"] = network_receive_packets_per_second
        if network_transmit_bytes_per_second is not UNSET:
            field_dict["network_transmit_bytes_per_second"] = network_transmit_bytes_per_second
        if network_transmit_dropped_per_second is not UNSET:
            field_dict["network_transmit_dropped_per_second"] = network_transmit_dropped_per_second
        if network_transmit_packets_per_second is not UNSET:
            field_dict["network_transmit_packets_per_second"] = network_transmit_packets_per_second

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        time = datetime.datetime.fromisoformat(d.pop("time"))

        cpu_cores = d.pop("cpu_cores", UNSET)

        cpu_pressure_some_ratio = d.pop("cpu_pressure_some_ratio", UNSET)

        io_pressure_full_ratio = d.pop("io_pressure_full_ratio", UNSET)

        io_pressure_some_ratio = d.pop("io_pressure_some_ratio", UNSET)

        memory_bytes = d.pop("memory_bytes", UNSET)

        memory_pressure_full_ratio = d.pop("memory_pressure_full_ratio", UNSET)

        memory_pressure_some_ratio = d.pop("memory_pressure_some_ratio", UNSET)

        network_receive_bytes_per_second = d.pop("network_receive_bytes_per_second", UNSET)

        network_receive_dropped_per_second = d.pop("network_receive_dropped_per_second", UNSET)

        network_receive_packets_per_second = d.pop("network_receive_packets_per_second", UNSET)

        network_transmit_bytes_per_second = d.pop("network_transmit_bytes_per_second", UNSET)

        network_transmit_dropped_per_second = d.pop("network_transmit_dropped_per_second", UNSET)

        network_transmit_packets_per_second = d.pop("network_transmit_packets_per_second", UNSET)

        workspace_host_metrics_point = cls(
            time=time,
            cpu_cores=cpu_cores,
            cpu_pressure_some_ratio=cpu_pressure_some_ratio,
            io_pressure_full_ratio=io_pressure_full_ratio,
            io_pressure_some_ratio=io_pressure_some_ratio,
            memory_bytes=memory_bytes,
            memory_pressure_full_ratio=memory_pressure_full_ratio,
            memory_pressure_some_ratio=memory_pressure_some_ratio,
            network_receive_bytes_per_second=network_receive_bytes_per_second,
            network_receive_dropped_per_second=network_receive_dropped_per_second,
            network_receive_packets_per_second=network_receive_packets_per_second,
            network_transmit_bytes_per_second=network_transmit_bytes_per_second,
            network_transmit_dropped_per_second=network_transmit_dropped_per_second,
            network_transmit_packets_per_second=network_transmit_packets_per_second,
        )

        workspace_host_metrics_point.additional_properties = d
        return workspace_host_metrics_point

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
