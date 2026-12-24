from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.timeout_action import TimeoutAction, check_timeout_action

T = TypeVar("T", bound="WorkspaceTimeoutInput")


@_attrs_define(kw_only=True)
class WorkspaceTimeoutInput:
    """Sets when a workspace expires, counted from now.

    Attributes:
        action (None | str | TimeoutAction):
        seconds (int): Seconds from now until the workspace expires. The organization sets the limit, 86400 by default.
            0 turns expiration off, if the organization allows it. Example: 3600.
    """

    seconds: int
    action: None | str | TimeoutAction = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        action: None | str
        if isinstance(self.action, str):
            action = self.action
        else:
            action = self.action

        seconds = self.seconds

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "seconds": seconds,
            }
        )
        if action is not None:
            field_dict["action"] = action

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_action(data: object) -> None | str | TimeoutAction:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                action_type_0 = check_timeout_action(data)

                return action_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | str | TimeoutAction, data)

        action = _parse_action(d.pop("action", None))

        seconds = d.pop("seconds")

        workspace_timeout_input = cls(
            action=action,
            seconds=seconds,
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
