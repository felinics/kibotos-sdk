from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="BuildRegistryLoginInput")


@_attrs_define(kw_only=True)
class BuildRegistryLoginInput:
    """An account of a registry that images are pulled from.

    Attributes:
        password (str): Password or access token of the account.
        registry (str): Host of the registry. Use `docker.io` for Docker Hub. Example: ghcr.io.
        username (str): Username of the account. It cannot contain `:`. Example: octocat.
    """

    password: str = _attrs_field(repr=False)
    registry: str
    username: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        password = self.password

        registry = self.registry

        username = self.username

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "password": password,
                "registry": registry,
                "username": username,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        password = d.pop("password")

        registry = d.pop("registry")

        username = d.pop("username")

        build_registry_login_input = cls(
            password=password,
            registry=registry,
            username=username,
        )

        build_registry_login_input.additional_properties = d
        return build_registry_login_input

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
