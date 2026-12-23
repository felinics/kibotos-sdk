from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="WorkspaceHostMetricsPoint")


@_attrs_define(kw_only=True)
class WorkspaceHostMetricsPoint:
    """Usage in one step, measured from outside the workspace. Only `time` is always present.

    Attributes:
        cpu_cores (float | None): CPU time used per second, averaged over the step: 1.5 means one and a half cores were
            busy. Absent when not measured in this step.
        cpu_pressure_some_ratio (float | None): Share of the time, from 0 to 1, in which some tasks were waiting for
            CPU. Absent when not measured in this step.
        io_pressure_full_ratio (float | None): Share of the time, from 0 to 1, in which all tasks were waiting for disk
            reads and writes. Absent when not measured in this step.
        io_pressure_some_ratio (float | None): Share of the time, from 0 to 1, in which some tasks were waiting for disk
            reads and writes. Absent when not measured in this step.
        memory_bytes (int | None): Highest amount of memory in use during the step, in bytes. It includes the file cache
            of the workspace. Absent when not measured in this step.
        memory_pressure_full_ratio (float | None): Share of the time, from 0 to 1, in which all tasks were waiting for
            memory. Absent when not measured in this step.
        memory_pressure_some_ratio (float | None): Share of the time, from 0 to 1, in which some tasks were waiting for
            memory. Absent when not measured in this step.
        network_receive_bytes_per_second (float | None): Bytes received per second, averaged over the step. Absent when
            not measured in this step.
        network_receive_dropped_per_second (float | None): Incoming packets dropped per second, averaged over the step.
            Absent when not measured in this step.
        network_receive_packets_per_second (float | None): Packets received per second, averaged over the step. Absent
            when not measured in this step.
        network_transmit_bytes_per_second (float | None): Bytes sent per second, averaged over the step. Absent when not
            measured in this step.
        network_transmit_dropped_per_second (float | None): Outgoing packets dropped per second, averaged over the step.
            Absent when not measured in this step.
        network_transmit_packets_per_second (float | None): Packets sent per second, averaged over the step. Absent when
            not measured in this step.
        time (datetime.datetime): Start of the step.
    """

    time: datetime.datetime
    cpu_cores: float | None = None
    cpu_pressure_some_ratio: float | None = None
    io_pressure_full_ratio: float | None = None
    io_pressure_some_ratio: float | None = None
    memory_bytes: int | None = None
    memory_pressure_full_ratio: float | None = None
    memory_pressure_some_ratio: float | None = None
    network_receive_bytes_per_second: float | None = None
    network_receive_dropped_per_second: float | None = None
    network_receive_packets_per_second: float | None = None
    network_transmit_bytes_per_second: float | None = None
    network_transmit_dropped_per_second: float | None = None
    network_transmit_packets_per_second: float | None = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        cpu_cores: float | None
        cpu_cores = self.cpu_cores

        cpu_pressure_some_ratio: float | None
        cpu_pressure_some_ratio = self.cpu_pressure_some_ratio

        io_pressure_full_ratio: float | None
        io_pressure_full_ratio = self.io_pressure_full_ratio

        io_pressure_some_ratio: float | None
        io_pressure_some_ratio = self.io_pressure_some_ratio

        memory_bytes: int | None
        memory_bytes = self.memory_bytes

        memory_pressure_full_ratio: float | None
        memory_pressure_full_ratio = self.memory_pressure_full_ratio

        memory_pressure_some_ratio: float | None
        memory_pressure_some_ratio = self.memory_pressure_some_ratio

        network_receive_bytes_per_second: float | None
        network_receive_bytes_per_second = self.network_receive_bytes_per_second

        network_receive_dropped_per_second: float | None
        network_receive_dropped_per_second = self.network_receive_dropped_per_second

        network_receive_packets_per_second: float | None
        network_receive_packets_per_second = self.network_receive_packets_per_second

        network_transmit_bytes_per_second: float | None
        network_transmit_bytes_per_second = self.network_transmit_bytes_per_second

        network_transmit_dropped_per_second: float | None
        network_transmit_dropped_per_second = self.network_transmit_dropped_per_second

        network_transmit_packets_per_second: float | None
        network_transmit_packets_per_second = self.network_transmit_packets_per_second

        time = self.time.isoformat()

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "time": time,
            }
        )
        if cpu_cores is not None:
            field_dict["cpu_cores"] = cpu_cores
        if cpu_pressure_some_ratio is not None:
            field_dict["cpu_pressure_some_ratio"] = cpu_pressure_some_ratio
        if io_pressure_full_ratio is not None:
            field_dict["io_pressure_full_ratio"] = io_pressure_full_ratio
        if io_pressure_some_ratio is not None:
            field_dict["io_pressure_some_ratio"] = io_pressure_some_ratio
        if memory_bytes is not None:
            field_dict["memory_bytes"] = memory_bytes
        if memory_pressure_full_ratio is not None:
            field_dict["memory_pressure_full_ratio"] = memory_pressure_full_ratio
        if memory_pressure_some_ratio is not None:
            field_dict["memory_pressure_some_ratio"] = memory_pressure_some_ratio
        if network_receive_bytes_per_second is not None:
            field_dict["network_receive_bytes_per_second"] = (
                network_receive_bytes_per_second
            )
        if network_receive_dropped_per_second is not None:
            field_dict["network_receive_dropped_per_second"] = (
                network_receive_dropped_per_second
            )
        if network_receive_packets_per_second is not None:
            field_dict["network_receive_packets_per_second"] = (
                network_receive_packets_per_second
            )
        if network_transmit_bytes_per_second is not None:
            field_dict["network_transmit_bytes_per_second"] = (
                network_transmit_bytes_per_second
            )
        if network_transmit_dropped_per_second is not None:
            field_dict["network_transmit_dropped_per_second"] = (
                network_transmit_dropped_per_second
            )
        if network_transmit_packets_per_second is not None:
            field_dict["network_transmit_packets_per_second"] = (
                network_transmit_packets_per_second
            )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_cpu_cores(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        cpu_cores = _parse_cpu_cores(d.pop("cpu_cores", None))

        def _parse_cpu_pressure_some_ratio(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        cpu_pressure_some_ratio = _parse_cpu_pressure_some_ratio(
            d.pop("cpu_pressure_some_ratio", None)
        )

        def _parse_io_pressure_full_ratio(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        io_pressure_full_ratio = _parse_io_pressure_full_ratio(
            d.pop("io_pressure_full_ratio", None)
        )

        def _parse_io_pressure_some_ratio(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        io_pressure_some_ratio = _parse_io_pressure_some_ratio(
            d.pop("io_pressure_some_ratio", None)
        )

        def _parse_memory_bytes(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        memory_bytes = _parse_memory_bytes(d.pop("memory_bytes", None))

        def _parse_memory_pressure_full_ratio(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        memory_pressure_full_ratio = _parse_memory_pressure_full_ratio(
            d.pop("memory_pressure_full_ratio", None)
        )

        def _parse_memory_pressure_some_ratio(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        memory_pressure_some_ratio = _parse_memory_pressure_some_ratio(
            d.pop("memory_pressure_some_ratio", None)
        )

        def _parse_network_receive_bytes_per_second(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        network_receive_bytes_per_second = _parse_network_receive_bytes_per_second(
            d.pop("network_receive_bytes_per_second", None)
        )

        def _parse_network_receive_dropped_per_second(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        network_receive_dropped_per_second = _parse_network_receive_dropped_per_second(
            d.pop("network_receive_dropped_per_second", None)
        )

        def _parse_network_receive_packets_per_second(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        network_receive_packets_per_second = _parse_network_receive_packets_per_second(
            d.pop("network_receive_packets_per_second", None)
        )

        def _parse_network_transmit_bytes_per_second(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        network_transmit_bytes_per_second = _parse_network_transmit_bytes_per_second(
            d.pop("network_transmit_bytes_per_second", None)
        )

        def _parse_network_transmit_dropped_per_second(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        network_transmit_dropped_per_second = (
            _parse_network_transmit_dropped_per_second(
                d.pop("network_transmit_dropped_per_second", None)
            )
        )

        def _parse_network_transmit_packets_per_second(data: object) -> float | None:
            if data is None:
                return data
            return cast(float | None, data)

        network_transmit_packets_per_second = (
            _parse_network_transmit_packets_per_second(
                d.pop("network_transmit_packets_per_second", None)
            )
        )

        time = datetime.datetime.fromisoformat(d.pop("time"))

        workspace_host_metrics_point = cls(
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
            time=time,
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
