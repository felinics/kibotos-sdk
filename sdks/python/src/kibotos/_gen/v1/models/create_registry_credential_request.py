from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="CreateRegistryCredentialRequest")


@_attrs_define(kw_only=True)
class CreateRegistryCredentialRequest:
    """Selects the repository to push to.

    Attributes:
        lifetime_seconds (int | None): Seconds until the credential expires, from 60 to 3600.
        repository (str): Name of one image repository of the organization, without prefix, tag or digest. It may
            contain slashes. Example: images/runner.
        zone (None | str): Zone whose registry to push to. Defaults to the default zone of the organization.
    """

    repository: str
    lifetime_seconds: int | None = None
    zone: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        lifetime_seconds: int | None
        lifetime_seconds = self.lifetime_seconds

        repository = self.repository

        zone: None | str
        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "repository": repository,
            }
        )
        if lifetime_seconds is not None:
            field_dict["lifetime_seconds"] = lifetime_seconds
        if zone is not None:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_lifetime_seconds(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        lifetime_seconds = _parse_lifetime_seconds(d.pop("lifetime_seconds", None))

        repository = d.pop("repository")

        def _parse_zone(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        zone = _parse_zone(d.pop("zone", None))

        create_registry_credential_request = cls(
            lifetime_seconds=lifetime_seconds,
            repository=repository,
            zone=zone,
        )

        create_registry_credential_request.additional_properties = d
        return create_registry_credential_request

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
