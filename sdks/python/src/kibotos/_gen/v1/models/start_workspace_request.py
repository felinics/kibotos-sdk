from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.workspace_timeout_input import WorkspaceTimeoutInput


T = TypeVar("T", bound="StartWorkspaceRequest")


@_attrs_define(kw_only=True)
class StartWorkspaceRequest:
    """Options for a start.

    Attributes:
        timeout (None | WorkspaceTimeoutInput): When the workspace expires. Defaults to stopping it after one hour, or
            after the limit of the organization if that is shorter.
    """

    timeout: None | WorkspaceTimeoutInput = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.workspace_timeout_input import (
            WorkspaceTimeoutInput,  # noqa: PLC0415
        )

        timeout: dict[str, Any] | None
        if isinstance(self.timeout, WorkspaceTimeoutInput):
            timeout = self.timeout.to_dict()
        else:
            timeout = self.timeout

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update({})
        if timeout is not None:
            field_dict["timeout"] = timeout

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.workspace_timeout_input import (
            WorkspaceTimeoutInput,  # noqa: PLC0415
        )

        d = dict(src_dict)

        def _parse_timeout(data: object) -> None | WorkspaceTimeoutInput:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                timeout_type_0 = WorkspaceTimeoutInput.from_dict(data)

                return timeout_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | WorkspaceTimeoutInput, data)

        timeout = _parse_timeout(d.pop("timeout", None))

        start_workspace_request = cls(
            timeout=timeout,
        )

        start_workspace_request.additional_properties = d
        return start_workspace_request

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
