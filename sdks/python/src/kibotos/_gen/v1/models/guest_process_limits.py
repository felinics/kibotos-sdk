from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="GuestProcessLimits")


@_attrs_define(kw_only=True)
class GuestProcessLimits:
    """How often processes reached a limit since the latest start. A group is a process started in the workspace on
    request, with its children.

        Attributes:
            guest_oom_kills (int): All processes that the kernel ended because memory ran out, including system services.
            managed_oom_kills (int): Processes of these groups that the kernel ended because memory ran out.
            managed_task_limit_hits (int): Times a process or thread could not start because all groups together had too
                many.
            session_task_limit_hits (int): Times a process or thread could not start because its group of processes had too
                many.
    """

    guest_oom_kills: int
    managed_oom_kills: int
    managed_task_limit_hits: int
    session_task_limit_hits: int
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        guest_oom_kills = self.guest_oom_kills

        managed_oom_kills = self.managed_oom_kills

        managed_task_limit_hits = self.managed_task_limit_hits

        session_task_limit_hits = self.session_task_limit_hits

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "guest_oom_kills": guest_oom_kills,
                "managed_oom_kills": managed_oom_kills,
                "managed_task_limit_hits": managed_task_limit_hits,
                "session_task_limit_hits": session_task_limit_hits,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        guest_oom_kills = d.pop("guest_oom_kills")

        managed_oom_kills = d.pop("managed_oom_kills")

        managed_task_limit_hits = d.pop("managed_task_limit_hits")

        session_task_limit_hits = d.pop("session_task_limit_hits")

        guest_process_limits = cls(
            guest_oom_kills=guest_oom_kills,
            managed_oom_kills=managed_oom_kills,
            managed_task_limit_hits=managed_task_limit_hits,
            session_task_limit_hits=session_task_limit_hits,
        )

        guest_process_limits.additional_properties = d
        return guest_process_limits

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
