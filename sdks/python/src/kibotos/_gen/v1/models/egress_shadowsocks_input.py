from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.shadowsocks_method import ShadowsocksMethod, check_shadowsocks_method

T = TypeVar("T", bound="EgressShadowsocksInput")


@_attrs_define(kw_only=True)
class EgressShadowsocksInput:
    """The Shadowsocks 2022 (SIP022) server to use.

    Attributes:
        address (str): Address of the server as `host:port`. It must be public: private, loopback, link-local and other
            special-purpose addresses are refused, as is a host name that resolves to one.
        method (ShadowsocksMethod | str):
        password (str): Key of the user in standard base64: 16 bytes for `2022-blake3-aes-128-gcm`, 32 bytes for the
            others. The AES methods accept up to three identity keys before it, separated by colons. It is never returned,
            so send it again whenever you replace the configuration.
    """

    address: str
    method: ShadowsocksMethod | str
    password: str = _attrs_field(repr=False)
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        address = self.address

        method: str
        if isinstance(self.method, str):
            method = self.method
        else:
            method = self.method

        password = self.password

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "address": address,
                "method": method,
                "password": password,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        address = d.pop("address")

        def _parse_method(data: object) -> ShadowsocksMethod | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                method_type_0 = check_shadowsocks_method(data)

                return method_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(ShadowsocksMethod | str, data)

        method = _parse_method(d.pop("method"))

        password = d.pop("password")

        egress_shadowsocks_input = cls(
            address=address,
            method=method,
            password=password,
        )

        egress_shadowsocks_input.additional_properties = d
        return egress_shadowsocks_input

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
