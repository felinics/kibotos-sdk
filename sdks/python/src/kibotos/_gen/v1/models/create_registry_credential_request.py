from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

T = TypeVar("T", bound="CreateRegistryCredentialRequest")


@_attrs_define
class CreateRegistryCredentialRequest:
    """
    Attributes:
        repository (str): Repository is a single OCI repository relative to the tenant prefix, without a tag or digest.
            Example: images/runner.
        lifetime_seconds (int | Unset):  Default: 3600.
        zone (str | Unset):
    """

    repository: str
    lifetime_seconds: int | Unset = 3600
    zone: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        repository = self.repository

        lifetime_seconds = self.lifetime_seconds

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "repository": repository,
            }
        )
        if lifetime_seconds is not UNSET:
            field_dict["lifetime_seconds"] = lifetime_seconds
        if zone is not UNSET:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        repository = d.pop("repository")

        lifetime_seconds = d.pop("lifetime_seconds", UNSET)

        zone = d.pop("zone", UNSET)

        create_registry_credential_request = cls(
            repository=repository,
            lifetime_seconds=lifetime_seconds,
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
