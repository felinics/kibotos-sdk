from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.egress_protocol import EgressProtocol, check_egress_protocol

if TYPE_CHECKING:
    from ..models.create_egress_request_labels_type_0 import (
        CreateEgressRequestLabelsType0,
    )
    from ..models.egress_shadowsocks_input import EgressShadowsocksInput
    from ..models.egress_socks_5_input import EgressSocks5Input
    from ..models.egress_wire_guard_input import EgressWireGuardInput


T = TypeVar("T", bound="CreateEgressRequest")


@_attrs_define(kw_only=True)
class CreateEgressRequest:
    """Describes the egress to create.

    Attributes:
        icmp_enabled (bool | None): Whether ICMP and ICMPv6 echo requests (ping) go through this egress. Only WireGuard
            supports it. Off by default.
        labels (CreateEgressRequestLabelsType0 | None): Your own key-value pairs: at most 64. Keys have 1 to 63
            lowercase letters, digits, `-`, `_` or `.`; values have at most 63 letters, digits, `-`, `_` or `.` and may be
            empty. Both start and end with a letter or digit.
        name (None | str): Display name. It does not have to be unique. Example: corp-socks5.
        protocol (EgressProtocol | str):
        shadowsocks (EgressShadowsocksInput | None): Shadowsocks server. Required when `protocol` is `shadowsocks`, and
            rejected otherwise.
        socks5 (EgressSocks5Input | None): SOCKS5 server. Required when `protocol` is `socks5`, and rejected otherwise.
        udp_enabled (bool | None): Whether UDP traffic to the destinations in a network policy, including queries to a
            `udp` resolver, goes through this egress. With SOCKS5 the UDP datagrams travel unencrypted, even when TLS is on.
            Off by default. Example: True.
        wireguard (EgressWireGuardInput | None): WireGuard tunnel. Required when `protocol` is `wireguard`, and rejected
            otherwise.
        zone (None | str): Zone to create it in. Defaults to the default zone of the organization. Example: global-1.
    """

    protocol: EgressProtocol | str
    icmp_enabled: bool | None = None
    labels: CreateEgressRequestLabelsType0 | None = None
    name: None | str = None
    shadowsocks: EgressShadowsocksInput | None = None
    socks5: EgressSocks5Input | None = None
    udp_enabled: bool | None = None
    wireguard: EgressWireGuardInput | None = None
    zone: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.create_egress_request_labels_type_0 import (
            CreateEgressRequestLabelsType0,  # noqa: PLC0415
        )
        from ..models.egress_shadowsocks_input import (
            EgressShadowsocksInput,  # noqa: PLC0415
        )
        from ..models.egress_socks_5_input import EgressSocks5Input  # noqa: PLC0415
        from ..models.egress_wire_guard_input import (
            EgressWireGuardInput,  # noqa: PLC0415
        )

        icmp_enabled: bool | None
        icmp_enabled = self.icmp_enabled

        labels: dict[str, Any] | None
        if isinstance(self.labels, CreateEgressRequestLabelsType0):
            labels = self.labels.to_dict()
        else:
            labels = self.labels

        name: None | str
        name = self.name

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

        zone: None | str
        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "protocol": protocol,
            }
        )
        if icmp_enabled is not None:
            field_dict["icmp_enabled"] = icmp_enabled
        if labels is not None:
            field_dict["labels"] = labels
        if name is not None:
            field_dict["name"] = name
        if shadowsocks is not None:
            field_dict["shadowsocks"] = shadowsocks
        if socks5 is not None:
            field_dict["socks5"] = socks5
        if udp_enabled is not None:
            field_dict["udp_enabled"] = udp_enabled
        if wireguard is not None:
            field_dict["wireguard"] = wireguard
        if zone is not None:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.create_egress_request_labels_type_0 import (
            CreateEgressRequestLabelsType0,  # noqa: PLC0415
        )
        from ..models.egress_shadowsocks_input import (
            EgressShadowsocksInput,  # noqa: PLC0415
        )
        from ..models.egress_socks_5_input import EgressSocks5Input  # noqa: PLC0415
        from ..models.egress_wire_guard_input import (
            EgressWireGuardInput,  # noqa: PLC0415
        )

        d = dict(src_dict)

        def _parse_icmp_enabled(data: object) -> bool | None:
            if data is None:
                return data
            return cast(bool | None, data)

        icmp_enabled = _parse_icmp_enabled(d.pop("icmp_enabled", None))

        def _parse_labels(data: object) -> CreateEgressRequestLabelsType0 | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                labels_type_0 = CreateEgressRequestLabelsType0.from_dict(data)

                return labels_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(CreateEgressRequestLabelsType0 | None, data)

        labels = _parse_labels(d.pop("labels", None))

        def _parse_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        name = _parse_name(d.pop("name", None))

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

        def _parse_zone(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        zone = _parse_zone(d.pop("zone", None))

        create_egress_request = cls(
            icmp_enabled=icmp_enabled,
            labels=labels,
            name=name,
            protocol=protocol,
            shadowsocks=shadowsocks,
            socks5=socks5,
            udp_enabled=udp_enabled,
            wireguard=wireguard,
            zone=zone,
        )

        create_egress_request.additional_properties = d
        return create_egress_request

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
