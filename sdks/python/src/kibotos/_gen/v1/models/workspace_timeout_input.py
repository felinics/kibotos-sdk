from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.timeout_action import TimeoutAction, check_timeout_action
from ..types import UNSET, Unset

T = TypeVar("T", bound="WorkspaceTimeoutInput")


@_attrs_define
class WorkspaceTimeoutInput:
    """Sets when a workspace expires, counted from now.

    Attributes:
        seconds (int): Seconds from now until the workspace expires. The organization sets the limit, 86400 by default.
            0 turns expiration off, if the organization allows it. Example: 3600.
        action (str | TimeoutAction | Unset):
    """

    seconds: int
    action: str | TimeoutAction | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        seconds = self.seconds

        action: str | Unset
        if isinstance(self.action, Unset):
            action = UNSET
        elif isinstance(self.action, str):
            action = self.action
        else:
            action = self.action

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "seconds": seconds,
            }
        )
        if action is not UNSET:
            field_dict["action"] = action

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        seconds = d.pop("seconds")

        def _parse_action(data: object) -> str | TimeoutAction | Unset:
            if isinstance(data, Unset):
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                action_type_0 = check_timeout_action(data)

                return action_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(str | TimeoutAction | Unset, data)

        action = _parse_action(d.pop("action", UNSET))

        workspace_timeout_input = cls(
            seconds=seconds,
            action=action,
        )

        workspace_timeout_input.additional_properties = d
        return workspace_timeout_input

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
