from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.egress_protocol import EgressProtocol, check_egress_protocol
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.egress_shadowsocks_input import EgressShadowsocksInput
    from ..models.egress_socks_5_input import EgressSocks5Input
    from ..models.egress_wire_guard_input import EgressWireGuardInput


T = TypeVar("T", bound="ReplaceEgressRequest")


@_attrs_define
class ReplaceEgressRequest:
    """The complete new configuration of an egress, passwords and keys included. While a workspace uses the egress, its
    protocol cannot change.

        Attributes:
            protocol (EgressProtocol | str):
            drain_seconds (int | Unset): Deprecated and without effect: existing connections are cut when the new
                configuration takes effect. Still checked to be between 0 and 3600, and to be 0 for WireGuard. Example: 60.
            icmp_enabled (bool | Unset): Whether ICMP and ICMPv6 echo requests (ping) go through this egress. Only WireGuard
                supports it. Off by default.
            shadowsocks (EgressShadowsocksInput | Unset): The Shadowsocks 2022 (SIP022) server to use.
            socks5 (EgressSocks5Input | Unset): The SOCKS5 server to use.
            udp_enabled (bool | Unset): Whether UDP traffic to the destinations in a network policy, including queries to a
                `udp` resolver, goes through this egress. With SOCKS5 the UDP datagrams travel unencrypted, even when TLS is on.
                Off by default. Example: True.
            wireguard (EgressWireGuardInput | Unset): The WireGuard tunnel to use. The keys are never returned, so send them
                again whenever you replace the configuration.
    """

    protocol: EgressProtocol | str
    drain_seconds: int | Unset = UNSET
    icmp_enabled: bool | Unset = UNSET
    shadowsocks: EgressShadowsocksInput | Unset = UNSET
    socks5: EgressSocks5Input | Unset = UNSET
    udp_enabled: bool | Unset = UNSET
    wireguard: EgressWireGuardInput | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        protocol: str
        if isinstance(self.protocol, str):
            protocol = self.protocol
        else:
            protocol = self.protocol

        drain_seconds = self.drain_seconds

        icmp_enabled = self.icmp_enabled

        shadowsocks: dict[str, Any] | Unset = UNSET
        if not isinstance(self.shadowsocks, Unset):
            shadowsocks = self.shadowsocks.to_dict()

        socks5: dict[str, Any] | Unset = UNSET
        if not isinstance(self.socks5, Unset):
            socks5 = self.socks5.to_dict()

        udp_enabled = self.udp_enabled

        wireguard: dict[str, Any] | Unset = UNSET
        if not isinstance(self.wireguard, Unset):
            wireguard = self.wireguard.to_dict()

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "protocol": protocol,
            }
        )
        if drain_seconds is not UNSET:
            field_dict["drain_seconds"] = drain_seconds
        if icmp_enabled is not UNSET:
            field_dict["icmp_enabled"] = icmp_enabled
        if shadowsocks is not UNSET:
            field_dict["shadowsocks"] = shadowsocks
        if socks5 is not UNSET:
            field_dict["socks5"] = socks5
        if udp_enabled is not UNSET:
            field_dict["udp_enabled"] = udp_enabled
        if wireguard is not UNSET:
            field_dict["wireguard"] = wireguard

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.egress_shadowsocks_input import EgressShadowsocksInput  # noqa: PLC0415
        from ..models.egress_socks_5_input import EgressSocks5Input  # noqa: PLC0415
        from ..models.egress_wire_guard_input import EgressWireGuardInput  # noqa: PLC0415

        d = dict(src_dict)

        def _parse_protocol(data: object) -> EgressProtocol | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                protocol_type_0 = check_egress_protocol(data)

                return protocol_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(EgressProtocol | str, data)

        protocol = _parse_protocol(d.pop("protocol"))

        drain_seconds = d.pop("drain_seconds", UNSET)

        icmp_enabled = d.pop("icmp_enabled", UNSET)

        _shadowsocks = d.pop("shadowsocks", UNSET)
        shadowsocks: EgressShadowsocksInput | Unset
        if isinstance(_shadowsocks, Unset):
            shadowsocks = UNSET
        else:
            shadowsocks = EgressShadowsocksInput.from_dict(_shadowsocks)

        _socks5 = d.pop("socks5", UNSET)
        socks5: EgressSocks5Input | Unset
        if isinstance(_socks5, Unset):
            socks5 = UNSET
        else:
            socks5 = EgressSocks5Input.from_dict(_socks5)

        udp_enabled = d.pop("udp_enabled", UNSET)

        _wireguard = d.pop("wireguard", UNSET)
        wireguard: EgressWireGuardInput | Unset
        if isinstance(_wireguard, Unset):
            wireguard = UNSET
        else:
            wireguard = EgressWireGuardInput.from_dict(_wireguard)

        replace_egress_request = cls(
            protocol=protocol,
            drain_seconds=drain_seconds,
            icmp_enabled=icmp_enabled,
            shadowsocks=shadowsocks,
            socks5=socks5,
            udp_enabled=udp_enabled,
            wireguard=wireguard,
        )

        replace_egress_request.additional_properties = d
        return replace_egress_request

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
