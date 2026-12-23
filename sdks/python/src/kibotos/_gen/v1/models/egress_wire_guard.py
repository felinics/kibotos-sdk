from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="EgressWireGuard")


@_attrs_define(kw_only=True)
class EgressWireGuard:
    """A WireGuard tunnel. The private and preshared keys are never returned.

    Attributes:
        addresses (list[str]): Addresses of the client inside the tunnel, at most one IPv4 and one IPv6 address.
        endpoint (str): Address of the peer as `host:port`.
        mtu (int): MTU of the tunnel in bytes.
        peer_public_key (str): Public key of the peer, the standard base64 encoding of 32 bytes.
        public_key (str): Public key that belongs to your private key, the standard base64 encoding of 32 bytes.
            Register it with the peer.
    """

    addresses: list[str]
    endpoint: str
    mtu: int
    peer_public_key: str
    public_key: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        addresses = self.addresses

        endpoint = self.endpoint

        mtu = self.mtu

        peer_public_key = self.peer_public_key

        public_key = self.public_key

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "addresses": addresses,
                "endpoint": endpoint,
                "mtu": mtu,
                "peer_public_key": peer_public_key,
                "public_key": public_key,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        addresses = cast(list[str], d.pop("addresses"))

        endpoint = d.pop("endpoint")

        mtu = d.pop("mtu")

        peer_public_key = d.pop("peer_public_key")

        public_key = d.pop("public_key")

        egress_wire_guard = cls(
            addresses=addresses,
            endpoint=endpoint,
            mtu=mtu,
            peer_public_key=peer_public_key,
            public_key=public_key,
        )

        egress_wire_guard.additional_properties = d
        return egress_wire_guard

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
