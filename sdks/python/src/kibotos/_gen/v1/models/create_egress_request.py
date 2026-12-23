from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.egress_protocol import EgressProtocol, check_egress_protocol
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.create_egress_request_labels import CreateEgressRequestLabels
    from ..models.egress_shadowsocks_input import EgressShadowsocksInput
    from ..models.egress_socks_5_input import EgressSocks5Input
    from ..models.egress_wire_guard_input import EgressWireGuardInput


T = TypeVar("T", bound="CreateEgressRequest")


@_attrs_define
class CreateEgressRequest:
    """
    Attributes:
        protocol (EgressProtocol | str):
        icmp_enabled (bool | Unset): ICMPEnabled Allows ICMP and ICMPv6 echo through a WireGuard tunnel.
        labels (CreateEgressRequestLabels | Unset):
        name (str | Unset):  Example: corp-socks5.
        shadowsocks (EgressShadowsocksInput | Unset):
        socks5 (EgressSocks5Input | Unset):
        udp_enabled (bool | Unset): UDPEnabled Forwards UDP traffic to policy destinations, including UDP resolver
            queries. SOCKS5 uses UDP ASSOCIATE with an unencrypted relay even when TLS is enabled. Example: True.
        wireguard (EgressWireGuardInput | Unset):
        zone (str | Unset):  Example: global-1.
    """

    protocol: EgressProtocol | str
    icmp_enabled: bool | Unset = UNSET
    labels: CreateEgressRequestLabels | Unset = UNSET
    name: str | Unset = UNSET
    shadowsocks: EgressShadowsocksInput | Unset = UNSET
    socks5: EgressSocks5Input | Unset = UNSET
    udp_enabled: bool | Unset = UNSET
    wireguard: EgressWireGuardInput | Unset = UNSET
    zone: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        protocol: str
        if isinstance(self.protocol, str):
            protocol = self.protocol
        else:
            protocol = self.protocol

        icmp_enabled = self.icmp_enabled

        labels: dict[str, Any] | Unset = UNSET
        if not isinstance(self.labels, Unset):
            labels = self.labels.to_dict()

        name = self.name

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

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "protocol": protocol,
            }
        )
        if icmp_enabled is not UNSET:
            field_dict["icmp_enabled"] = icmp_enabled
        if labels is not UNSET:
            field_dict["labels"] = labels
        if name is not UNSET:
            field_dict["name"] = name
        if shadowsocks is not UNSET:
            field_dict["shadowsocks"] = shadowsocks
        if socks5 is not UNSET:
            field_dict["socks5"] = socks5
        if udp_enabled is not UNSET:
            field_dict["udp_enabled"] = udp_enabled
        if wireguard is not UNSET:
            field_dict["wireguard"] = wireguard
        if zone is not UNSET:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.create_egress_request_labels import CreateEgressRequestLabels  # noqa: PLC0415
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

        icmp_enabled = d.pop("icmp_enabled", UNSET)

        _labels = d.pop("labels", UNSET)
        labels: CreateEgressRequestLabels | Unset
        if isinstance(_labels, Unset):
            labels = UNSET
        else:
            labels = CreateEgressRequestLabels.from_dict(_labels)

        name = d.pop("name", UNSET)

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

        zone = d.pop("zone", UNSET)

        create_egress_request = cls(
            protocol=protocol,
            icmp_enabled=icmp_enabled,
            labels=labels,
            name=name,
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
