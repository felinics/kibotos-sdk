from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.workspace_timeout_input import WorkspaceTimeoutInput


T = TypeVar("T", bound="StartWorkspaceRequest")


@_attrs_define
class StartWorkspaceRequest:
    """Options for a start.

    Attributes:
        timeout (WorkspaceTimeoutInput | Unset): Sets when a workspace expires, counted from now.
    """

    timeout: WorkspaceTimeoutInput | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        timeout: dict[str, Any] | Unset = UNSET
        if not isinstance(self.timeout, Unset):
            timeout = self.timeout.to_dict()

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update({})
        if timeout is not UNSET:
            field_dict["timeout"] = timeout

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.workspace_timeout_input import WorkspaceTimeoutInput  # noqa: PLC0415

        d = dict(src_dict)
        _timeout = d.pop("timeout", UNSET)
        timeout: WorkspaceTimeoutInput | Unset
        if isinstance(_timeout, Unset):
            timeout = UNSET
        else:
            timeout = WorkspaceTimeoutInput.from_dict(_timeout)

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
