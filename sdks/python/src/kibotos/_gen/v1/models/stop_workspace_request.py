from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="StopWorkspaceRequest")


@_attrs_define(kw_only=True)
class StopWorkspaceRequest:
    """Options for a stop.

    Attributes:
        force (bool | None): Stop at once instead of shutting down in order. Recent writes may be lost. Defaults to
            false. Example: False.
    """

    force: bool | None = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        force: bool | None
        force = self.force

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update({})
        if force is not None:
            field_dict["force"] = force

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_force(data: object) -> bool | None:
            if data is None:
                return data
            return cast(bool | None, data)

        force = _parse_force(d.pop("force", None))

        stop_workspace_request = cls(
            force=force,
        )

        stop_workspace_request.additional_properties = d
        return stop_workspace_request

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
