from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="GuestMemoryKill")


@_attrs_define(kw_only=True)
class GuestMemoryKill:
    """A group of processes that was ended to free memory.

    Attributes:
        anon_bytes (int): Memory in bytes that ending the processes freed.
        command (str): Name of that process, without arguments.
        full_stall_permille (int): Share of the preceding window, in thousandths, in which every process was waiting for
            memory.
        killed_at (datetime.datetime): When the processes were ended.
        pid (int): Process ID of the process that started the group, or of its largest process when the first had
            already exited.
        process_count (int): Number of processes ended.
        rss_bytes (int): Memory in bytes the processes occupied.
        saturated_for_ms (int): How long processes had been short of memory, in milliseconds.
        window_ms (int): Length of that window in milliseconds.
    """

    anon_bytes: int
    command: str
    full_stall_permille: int
    killed_at: datetime.datetime
    pid: int
    process_count: int
    rss_bytes: int
    saturated_for_ms: int
    window_ms: int
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        anon_bytes = self.anon_bytes

        command = self.command

        full_stall_permille = self.full_stall_permille

        killed_at = self.killed_at.isoformat()

        pid = self.pid

        process_count = self.process_count

        rss_bytes = self.rss_bytes

        saturated_for_ms = self.saturated_for_ms

        window_ms = self.window_ms

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "anon_bytes": anon_bytes,
                "command": command,
                "full_stall_permille": full_stall_permille,
                "killed_at": killed_at,
                "pid": pid,
                "process_count": process_count,
                "rss_bytes": rss_bytes,
                "saturated_for_ms": saturated_for_ms,
                "window_ms": window_ms,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        anon_bytes = d.pop("anon_bytes")

        command = d.pop("command")

        full_stall_permille = d.pop("full_stall_permille")

        killed_at = datetime.datetime.fromisoformat(d.pop("killed_at"))

        pid = d.pop("pid")

        process_count = d.pop("process_count")

        rss_bytes = d.pop("rss_bytes")

        saturated_for_ms = d.pop("saturated_for_ms")

        window_ms = d.pop("window_ms")

        guest_memory_kill = cls(
            anon_bytes=anon_bytes,
            command=command,
            full_stall_permille=full_stall_permille,
            killed_at=killed_at,
            pid=pid,
            process_count=process_count,
            rss_bytes=rss_bytes,
            saturated_for_ms=saturated_for_ms,
            window_ms=window_ms,
        )

        guest_memory_kill.additional_properties = d
        return guest_memory_kill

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
