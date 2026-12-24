from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.egress_protocol import EgressProtocol, check_egress_protocol

if TYPE_CHECKING:
    from ..models.egress_shadowsocks_input import EgressShadowsocksInput
    from ..models.egress_socks_5_input import EgressSocks5Input
    from ..models.egress_wire_guard_input import EgressWireGuardInput


T = TypeVar("T", bound="ReplaceEgressRequest")


@_attrs_define(kw_only=True)
class ReplaceEgressRequest:
    """The complete new configuration of an egress, passwords and keys included. While a workspace uses the egress, its
    protocol cannot change.

        Attributes:
            drain_seconds (int | None): Deprecated and without effect: existing connections are cut when the new
                configuration takes effect. Still checked to be between 0 and 3600, and to be 0 for WireGuard. Example: 60.
            icmp_enabled (bool | None): Whether ICMP and ICMPv6 echo requests (ping) go through this egress. Only WireGuard
                supports it. Off by default.
            protocol (EgressProtocol | str):
            shadowsocks (EgressShadowsocksInput | None): Shadowsocks server. Required when `protocol` is `shadowsocks`, and
                rejected otherwise.
            socks5 (EgressSocks5Input | None): SOCKS5 server. Required when `protocol` is `socks5`, and rejected otherwise.
            udp_enabled (bool | None): Whether UDP traffic to the destinations in a network policy, including queries to a
                `udp` resolver, goes through this egress. With SOCKS5 the UDP datagrams travel unencrypted, even when TLS is on.
                Off by default. Example: True.
            wireguard (EgressWireGuardInput | None): WireGuard tunnel. Required when `protocol` is `wireguard`, and rejected
                otherwise.
    """

    protocol: EgressProtocol | str
    drain_seconds: int | None = None
    icmp_enabled: bool | None = None
    shadowsocks: EgressShadowsocksInput | None = None
    socks5: EgressSocks5Input | None = None
    udp_enabled: bool | None = None
    wireguard: EgressWireGuardInput | None = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.egress_shadowsocks_input import (
            EgressShadowsocksInput,  # noqa: PLC0415
        )
        from ..models.egress_socks_5_input import EgressSocks5Input  # noqa: PLC0415
        from ..models.egress_wire_guard_input import (
            EgressWireGuardInput,  # noqa: PLC0415
        )

        drain_seconds: int | None
        drain_seconds = self.drain_seconds

        icmp_enabled: bool | None
        icmp_enabled = self.icmp_enabled

        protocol: str
        if isinstance(self.protocol, str):
            protocol = self.protocol
        else:
            protocol = self.protocol

        shadowsocks: dict[str, Any] | None
        if isinstance(self.shadowsocks, EgressShadowsocksInput):
            shadowsocks = self.shadowsocks.to_dict()
        else:
            shadowsocks = self.shadowsocks

        socks5: dict[str, Any] | None
        if isinstance(self.socks5, EgressSocks5Input):
            socks5 = self.socks5.to_dict()
        else:
            socks5 = self.socks5

        udp_enabled: bool | None
        udp_enabled = self.udp_enabled

        wireguard: dict[str, Any] | None
        if isinstance(self.wireguard, EgressWireGuardInput):
            wireguard = self.wireguard.to_dict()
        else:
            wireguard = self.wireguard

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "protocol": protocol,
            }
        )
        if drain_seconds is not None:
            field_dict["drain_seconds"] = drain_seconds
        if icmp_enabled is not None:
            field_dict["icmp_enabled"] = icmp_enabled
        if shadowsocks is not None:
            field_dict["shadowsocks"] = shadowsocks
        if socks5 is not None:
            field_dict["socks5"] = socks5
        if udp_enabled is not None:
            field_dict["udp_enabled"] = udp_enabled
        if wireguard is not None:
            field_dict["wireguard"] = wireguard

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.egress_shadowsocks_input import (
            EgressShadowsocksInput,  # noqa: PLC0415
        )
        from ..models.egress_socks_5_input import EgressSocks5Input  # noqa: PLC0415
        from ..models.egress_wire_guard_input import (
            EgressWireGuardInput,  # noqa: PLC0415
        )

        d = dict(src_dict)

        def _parse_drain_seconds(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        drain_seconds = _parse_drain_seconds(d.pop("drain_seconds", None))

        def _parse_icmp_enabled(data: object) -> bool | None:
            if data is None:
                return data
            return cast(bool | None, data)

        icmp_enabled = _parse_icmp_enabled(d.pop("icmp_enabled", None))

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

        def _parse_shadowsocks(data: object) -> EgressShadowsocksInput | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                shadowsocks_type_0 = EgressShadowsocksInput.from_dict(data)

                return shadowsocks_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(EgressShadowsocksInput | None, data)

        shadowsocks = _parse_shadowsocks(d.pop("shadowsocks", None))

        def _parse_socks5(data: object) -> EgressSocks5Input | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                socks5_type_0 = EgressSocks5Input.from_dict(data)

                return socks5_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(EgressSocks5Input | None, data)

        socks5 = _parse_socks5(d.pop("socks5", None))

        def _parse_udp_enabled(data: object) -> bool | None:
            if data is None:
                return data
            return cast(bool | None, data)

        udp_enabled = _parse_udp_enabled(d.pop("udp_enabled", None))

        def _parse_wireguard(data: object) -> EgressWireGuardInput | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                wireguard_type_0 = EgressWireGuardInput.from_dict(data)

                return wireguard_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(EgressWireGuardInput | None, data)

        wireguard = _parse_wireguard(d.pop("wireguard", None))

        replace_egress_request = cls(
            drain_seconds=drain_seconds,
            icmp_enabled=icmp_enabled,
            protocol=protocol,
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
