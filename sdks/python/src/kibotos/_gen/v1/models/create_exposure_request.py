from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

T = TypeVar("T", bound="CreateExposureRequest")


@_attrs_define
class CreateExposureRequest:
    """Describes the port to expose.

    Attributes:
        port (int): TCP port in the workspace, from 1 to 65535. Example: 8080.
        ttl_seconds (int | Unset): Seconds until the exposure expires, at least 1. Defaults to 3600, or to the limit of
            the organization if that is lower. The limit is at most 86400. Example: 3600.
    """

    port: int
    ttl_seconds: int | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        port = self.port

        ttl_seconds = self.ttl_seconds

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "port": port,
            }
        )
        if ttl_seconds is not UNSET:
            field_dict["ttl_seconds"] = ttl_seconds

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        port = d.pop("port")

        ttl_seconds = d.pop("ttl_seconds", UNSET)

        create_exposure_request = cls(
            port=port,
            ttl_seconds=ttl_seconds,
        )

        create_exposure_request.additional_properties = d
        return create_exposure_request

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
