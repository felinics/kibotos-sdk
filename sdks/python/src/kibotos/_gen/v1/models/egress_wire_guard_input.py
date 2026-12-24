from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="EgressWireGuardInput")


@_attrs_define(kw_only=True)
class EgressWireGuardInput:
    """The WireGuard tunnel to use. The keys are never returned, so send them again whenever you replace the configuration.

    Attributes:
        addresses (list[str]): Addresses of the client inside the tunnel: one IPv4 address, one IPv6 address or both,
            without a prefix length.
        endpoint (str): Address of the peer as `host:port`. It must be public: private, loopback, link-local and other
            special-purpose addresses are refused, as is a host name that resolves to one.
        mtu (int | None): MTU of the tunnel in bytes, from 1280 to 1420. 0 or omission selects 1420.
        peer_public_key (str): Public key of the peer, the standard base64 encoding of 32 bytes.
        preshared_key (None | str): Preshared key, the standard base64 encoding of 32 bytes. Omit it when the peer uses
            none.
        private_key (str): Private key of the client, the standard base64 encoding of 32 bytes.
    """

    addresses: list[str]
    endpoint: str
    peer_public_key: str
    private_key: str = _attrs_field(repr=False)
    mtu: int | None = None
    preshared_key: None | str = _attrs_field(default=None, repr=False)
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        addresses = self.addresses

        endpoint = self.endpoint

        mtu: int | None
        mtu = self.mtu

        peer_public_key = self.peer_public_key

        preshared_key: None | str
        preshared_key = self.preshared_key

        private_key = self.private_key

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "addresses": addresses,
                "endpoint": endpoint,
                "peer_public_key": peer_public_key,
                "private_key": private_key,
            }
        )
        if mtu is not None:
            field_dict["mtu"] = mtu
        if preshared_key is not None:
            field_dict["preshared_key"] = preshared_key

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        addresses = cast(list[str], d.pop("addresses"))

        endpoint = d.pop("endpoint")

        def _parse_mtu(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        mtu = _parse_mtu(d.pop("mtu", None))

        peer_public_key = d.pop("peer_public_key")

        def _parse_preshared_key(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        preshared_key = _parse_preshared_key(d.pop("preshared_key", None))

        private_key = d.pop("private_key")

        egress_wire_guard_input = cls(
            addresses=addresses,
            endpoint=endpoint,
            mtu=mtu,
            peer_public_key=peer_public_key,
            preshared_key=preshared_key,
            private_key=private_key,
        )

        egress_wire_guard_input.additional_properties = d
        return egress_wire_guard_input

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
