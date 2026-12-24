from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="BuildLogs")


@_attrs_define(kw_only=True)
class BuildLogs:
    """A part of the log of a build.

    Attributes:
        complete (bool): True when the build has ended and the log has nothing after `next_offset`. Example: False.
        data (str): Text of the log from `offset` on, whole lines where possible. Empty when there is nothing new. Every
            byte of a secret is replaced with `*`.
        next_offset (int): The offset to request next. Example: 4096.
        offset (int): Where `data` starts, in bytes from the beginning of the log. It is larger than the requested
            offset when that part of the log is no longer kept. Example: 0.
    """

    complete: bool
    data: str
    next_offset: int
    offset: int
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        complete = self.complete

        data = self.data

        next_offset = self.next_offset

        offset = self.offset

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "complete": complete,
                "data": data,
                "next_offset": next_offset,
                "offset": offset,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        complete = d.pop("complete")

        data = d.pop("data")

        next_offset = d.pop("next_offset")

        offset = d.pop("offset")

        build_logs = cls(
            complete=complete,
            data=data,
            next_offset=next_offset,
            offset=offset,
        )

        build_logs.additional_properties = d
        return build_logs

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
