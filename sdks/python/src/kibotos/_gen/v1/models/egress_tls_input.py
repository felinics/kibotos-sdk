from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="EgressTLSInput")


@_attrs_define(kw_only=True)
class EgressTLSInput:
    """TLS settings for the connection to an egress server. Send `{}` to use TLS with the defaults.

    Attributes:
        ca_cert (None | str): PEM certificates to trust instead of the system's. At most 64 KiB.
        server_name (None | str): Name to send and to verify against the certificate of the server. Defaults to the host
            of the address. Example: proxy.example.com.
    """

    ca_cert: None | str = None
    server_name: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        ca_cert: None | str
        ca_cert = self.ca_cert

        server_name: None | str
        server_name = self.server_name

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update({})
        if ca_cert is not None:
            field_dict["ca_cert"] = ca_cert
        if server_name is not None:
            field_dict["server_name"] = server_name

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_ca_cert(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        ca_cert = _parse_ca_cert(d.pop("ca_cert", None))

        def _parse_server_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        server_name = _parse_server_name(d.pop("server_name", None))

        egress_tls_input = cls(
            ca_cert=ca_cert,
            server_name=server_name,
        )

        egress_tls_input.additional_properties = d
        return egress_tls_input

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
