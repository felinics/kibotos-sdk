from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.workspace_stop_cause import WorkspaceStopCause, check_workspace_stop_cause
from ..models.workspace_stop_durability import (
    WorkspaceStopDurability,
    check_workspace_stop_durability,
)

T = TypeVar("T", bound="WorkspaceStop")


@_attrs_define(kw_only=True)
class WorkspaceStop:
    """How and why a workspace stopped.

    Attributes:
        cause (str | WorkspaceStopCause):
        durability (None | str | WorkspaceStopDurability): Whether everything written was confirmed to be saved. Null
            while the stop is in progress.
        message (None | str): Explanation for people. Null when there is none, as for a stop you requested.
    """

    cause: str | WorkspaceStopCause
    durability: None | str | WorkspaceStopDurability = None
    message: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        cause: str
        if isinstance(self.cause, str):
            cause = self.cause
        else:
            cause = self.cause

        durability: None | str
        if isinstance(self.durability, str):
            durability = self.durability
        else:
            durability = self.durability

        message: None | str
        message = self.message

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "cause": cause,
            }
        )
        if durability is not None:
            field_dict["durability"] = durability
        if message is not None:
            field_dict["message"] = message

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_cause(data: object) -> str | WorkspaceStopCause:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                cause_type_0 = check_workspace_stop_cause(data)

                return cause_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(str | WorkspaceStopCause, data)

        cause = _parse_cause(d.pop("cause"))

        def _parse_durability(data: object) -> None | str | WorkspaceStopDurability:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                durability_type_0_type_0 = check_workspace_stop_durability(data)

                return durability_type_0_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | str | WorkspaceStopDurability, data)

        durability = _parse_durability(d.pop("durability", None))

        def _parse_message(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        message = _parse_message(d.pop("message", None))

        workspace_stop = cls(
            cause=cause,
            durability=durability,
            message=message,
        )

        workspace_stop.additional_properties = d
        return workspace_stop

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
