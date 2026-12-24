from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="RegistryCredential")


@_attrs_define(kw_only=True)
class RegistryCredential:
    """A short-lived credential for pushing images to one repository. Push to
    `<registry>/<repository_prefix>/<repository>`.

        Attributes:
            expires_at (datetime.datetime): When the registry stops accepting the credential.
            password (str): Password to log in with. It is returned only once.
            registry (str): Host name of the registry, with the port when it is not 443.
            repository (str): Repository the credential can push to, below `repository_prefix`.
            repository_prefix (str): Path all repositories of the organization are under.
            username (str): User name to log in with.
            zone (str): Zone the registry belongs to.
    """

    expires_at: datetime.datetime
    password: str = _attrs_field(repr=False)
    registry: str
    repository: str
    repository_prefix: str
    username: str
    zone: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        expires_at = self.expires_at.isoformat()

        password = self.password

        registry = self.registry

        repository = self.repository

        repository_prefix = self.repository_prefix

        username = self.username

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "expires_at": expires_at,
                "password": password,
                "registry": registry,
                "repository": repository,
                "repository_prefix": repository_prefix,
                "username": username,
                "zone": zone,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        expires_at = datetime.datetime.fromisoformat(d.pop("expires_at"))

        password = d.pop("password")

        registry = d.pop("registry")

        repository = d.pop("repository")

        repository_prefix = d.pop("repository_prefix")

        username = d.pop("username")

        zone = d.pop("zone")

        registry_credential = cls(
            expires_at=expires_at,
            password=password,
            registry=registry,
            repository=repository,
            repository_prefix=repository_prefix,
            username=username,
            zone=zone,
        )

        registry_credential.additional_properties = d
        return registry_credential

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
