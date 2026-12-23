from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="SetWorkspaceDirectoriesRequest")


@_attrs_define(kw_only=True)
class SetWorkspaceDirectoriesRequest:
    """The complete list of directories to set on a workspace.

    Attributes:
        directories (list[str]): Up to 16 absolute paths. They must differ and must not be nested. An empty array
            removes all.
        expected_directories_revision (int): Value of `directories_revision` you last read. The request fails with `409
            conflict` when the list has changed since.
    """

    directories: list[str]
    expected_directories_revision: int
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        directories = self.directories

        expected_directories_revision = self.expected_directories_revision

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "directories": directories,
                "expected_directories_revision": expected_directories_revision,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        directories = cast(list[str], d.pop("directories"))

        expected_directories_revision = d.pop("expected_directories_revision")

        set_workspace_directories_request = cls(
            directories=directories,
            expected_directories_revision=expected_directories_revision,
        )

        set_workspace_directories_request.additional_properties = d
        return set_workspace_directories_request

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
