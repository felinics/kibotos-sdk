from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="WorkspaceResourcesInput")


@_attrs_define(kw_only=True)
class WorkspaceResourcesInput:
    """Compute resources to set. The zone may set upper limits.

    Attributes:
        disk_mib (int | None): Size in MiB of the writable layer. It can only grow. A new workspace gets the default of
            the zone; an update keeps the current value when omitted. Example: 20480.
        memory_mib (int | None): Memory in MiB, at least 128. A new workspace gets 1024 by default; an update keeps the
            current value when omitted. Example: 4096.
        vcpus (int | None): Number of virtual CPUs, at least 1. A new workspace gets 1 by default; an update keeps the
            current value when omitted. Example: 2.
    """

    disk_mib: int | None = None
    memory_mib: int | None = None
    vcpus: int | None = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        disk_mib: int | None
        disk_mib = self.disk_mib

        memory_mib: int | None
        memory_mib = self.memory_mib

        vcpus: int | None
        vcpus = self.vcpus

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update({})
        if disk_mib is not None:
            field_dict["disk_mib"] = disk_mib
        if memory_mib is not None:
            field_dict["memory_mib"] = memory_mib
        if vcpus is not None:
            field_dict["vcpus"] = vcpus

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_disk_mib(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        disk_mib = _parse_disk_mib(d.pop("disk_mib", None))

        def _parse_memory_mib(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        memory_mib = _parse_memory_mib(d.pop("memory_mib", None))

        def _parse_vcpus(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        vcpus = _parse_vcpus(d.pop("vcpus", None))

        workspace_resources_input = cls(
            disk_mib=disk_mib,
            memory_mib=memory_mib,
            vcpus=vcpus,
        )

        workspace_resources_input.additional_properties = d
        return workspace_resources_input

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
