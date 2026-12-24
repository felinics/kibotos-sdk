from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.shadowsocks_method import ShadowsocksMethod, check_shadowsocks_method

T = TypeVar("T", bound="EgressShadowsocks")


@_attrs_define(kw_only=True)
class EgressShadowsocks:
    """A Shadowsocks 2022 (SIP022) server. The password is never returned.

    Attributes:
        address (str): Address of the server as `host:port`.
        method (ShadowsocksMethod | str):
    """

    address: str
    method: ShadowsocksMethod | str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        address = self.address

        method: str
        if isinstance(self.method, str):
            method = self.method
        else:
            method = self.method

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "address": address,
                "method": method,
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

        egress_shadowsocks = cls(
            address=address,
            method=method,
        )

        egress_shadowsocks.additional_properties = d
        return egress_shadowsocks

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
