from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.directory_unmounted_reason import (
    DirectoryUnmountedReason,
    check_directory_unmounted_reason,
)
from ..types import UNSET, Unset

T = TypeVar("T", bound="WorkspaceDirectory")


@_attrs_define
class WorkspaceDirectory:
    """What the latest start of a workspace did with one directory.

    Attributes:
        mounted (bool): Whether the directory is mounted.
        path (str): Absolute path of the directory.
        retains_data (bool): Whether the directory is not mounted but its contents still take up space in the writable
            layer.
        unmounted_reason (DirectoryUnmountedReason | str | Unset):
    """

    mounted: bool
    path: str
    retains_data: bool
    unmounted_reason: DirectoryUnmountedReason | str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        mounted = self.mounted

        path = self.path

        retains_data = self.retains_data

        unmounted_reason: str | Unset
        if isinstance(self.unmounted_reason, Unset):
            unmounted_reason = UNSET
        elif isinstance(self.unmounted_reason, str):
            unmounted_reason = self.unmounted_reason
        else:
            unmounted_reason = self.unmounted_reason

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "mounted": mounted,
                "path": path,
                "retains_data": retains_data,
            }
        )
        if unmounted_reason is not UNSET:
            field_dict["unmounted_reason"] = unmounted_reason

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        mounted = d.pop("mounted")

        path = d.pop("path")

        retains_data = d.pop("retains_data")

        def _parse_unmounted_reason(data: object) -> DirectoryUnmountedReason | str | Unset:
            if isinstance(data, Unset):
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                unmounted_reason_type_0 = check_directory_unmounted_reason(data)

                return unmounted_reason_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(DirectoryUnmountedReason | str | Unset, data)

        unmounted_reason = _parse_unmounted_reason(d.pop("unmounted_reason", UNSET))

        workspace_directory = cls(
            mounted=mounted,
            path=path,
            retains_data=retains_data,
            unmounted_reason=unmounted_reason,
        )

        workspace_directory.additional_properties = d
        return workspace_directory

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
