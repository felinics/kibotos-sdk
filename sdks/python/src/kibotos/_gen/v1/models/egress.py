from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.egress_protocol import EgressProtocol, check_egress_protocol
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.egress_labels import EgressLabels
    from ..models.egress_shadowsocks import EgressShadowsocks
    from ..models.egress_socks_5 import EgressSocks5
    from ..models.egress_wire_guard import EgressWireGuard


T = TypeVar("T", bound="Egress")


@_attrs_define
class Egress:
    """A proxy or tunnel of the organization that workspaces can send traffic through.

    Attributes:
        created_at (datetime.datetime): When the egress was created.
        icmp_enabled (bool): Whether ICMP and ICMPv6 echo requests (ping) go through this egress. Only WireGuard
            supports it.
        id (str): Identifier of the egress. Example: egr_01jd8k3m9qv7x2n4p6r8t0w2z1.
        labels (EgressLabels): Your own key-value pairs, for filtering and bookkeeping. At most 64.
        name (None | str): Display name. It does not have to be unique. Null when not set. Example: corp-socks5.
        protocol (EgressProtocol | str):
        revision (int): Number that goes up by one each time the configuration is replaced. Example: 1.
        udp_enabled (bool): Whether UDP traffic to the destinations in a network policy, including queries to a `udp`
            resolver, goes through this egress. With SOCKS5 the UDP datagrams travel unencrypted, even when TLS is on.
            Example: True.
        updated_at (datetime.datetime): When the egress last changed.
        zone (str): Zone the egress is in. Only workspaces in this zone can use it. Example: global-1.
        shadowsocks (EgressShadowsocks | Unset): A Shadowsocks 2022 (SIP022) server. The password is never returned.
        socks5 (EgressSocks5 | Unset): A SOCKS5 server. The password is never returned.
        wireguard (EgressWireGuard | Unset): A WireGuard tunnel. The private and preshared keys are never returned.
    """

    created_at: datetime.datetime
    icmp_enabled: bool
    id: str
    labels: EgressLabels
    name: None | str
    protocol: EgressProtocol | str
    revision: int
    udp_enabled: bool
    updated_at: datetime.datetime
    zone: str
    shadowsocks: EgressShadowsocks | Unset = UNSET
    socks5: EgressSocks5 | Unset = UNSET
    wireguard: EgressWireGuard | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        created_at = self.created_at.isoformat()

        icmp_enabled = self.icmp_enabled

        id = self.id

        labels = self.labels.to_dict()

        name: None | str
        name = self.name

        protocol: str
        if isinstance(self.protocol, str):
            protocol = self.protocol
        else:
            protocol = self.protocol

        revision = self.revision

        udp_enabled = self.udp_enabled

        updated_at = self.updated_at.isoformat()

        zone = self.zone

        shadowsocks: dict[str, Any] | Unset = UNSET
        if not isinstance(self.shadowsocks, Unset):
            shadowsocks = self.shadowsocks.to_dict()

        socks5: dict[str, Any] | Unset = UNSET
        if not isinstance(self.socks5, Unset):
            socks5 = self.socks5.to_dict()

        wireguard: dict[str, Any] | Unset = UNSET
        if not isinstance(self.wireguard, Unset):
            wireguard = self.wireguard.to_dict()

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "created_at": created_at,
                "icmp_enabled": icmp_enabled,
                "id": id,
                "labels": labels,
                "name": name,
                "protocol": protocol,
                "revision": revision,
                "udp_enabled": udp_enabled,
                "updated_at": updated_at,
                "zone": zone,
            }
        )
        if shadowsocks is not UNSET:
            field_dict["shadowsocks"] = shadowsocks
        if socks5 is not UNSET:
            field_dict["socks5"] = socks5
        if wireguard is not UNSET:
            field_dict["wireguard"] = wireguard

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.egress_labels import EgressLabels  # noqa: PLC0415
        from ..models.egress_shadowsocks import EgressShadowsocks  # noqa: PLC0415
        from ..models.egress_socks_5 import EgressSocks5  # noqa: PLC0415
        from ..models.egress_wire_guard import EgressWireGuard  # noqa: PLC0415

        d = dict(src_dict)
        created_at = datetime.datetime.fromisoformat(d.pop("created_at"))

        icmp_enabled = d.pop("icmp_enabled")

        id = d.pop("id")

        labels = EgressLabels.from_dict(d.pop("labels"))

        def _parse_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        name = _parse_name(d.pop("name"))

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

        revision = d.pop("revision")

        udp_enabled = d.pop("udp_enabled")

        updated_at = datetime.datetime.fromisoformat(d.pop("updated_at"))

        zone = d.pop("zone")

        _shadowsocks = d.pop("shadowsocks", UNSET)
        shadowsocks: EgressShadowsocks | Unset
        if isinstance(_shadowsocks, Unset):
            shadowsocks = UNSET
        else:
            shadowsocks = EgressShadowsocks.from_dict(_shadowsocks)

        _socks5 = d.pop("socks5", UNSET)
        socks5: EgressSocks5 | Unset
        if isinstance(_socks5, Unset):
            socks5 = UNSET
        else:
            socks5 = EgressSocks5.from_dict(_socks5)

        _wireguard = d.pop("wireguard", UNSET)
        wireguard: EgressWireGuard | Unset
        if isinstance(_wireguard, Unset):
            wireguard = UNSET
        else:
            wireguard = EgressWireGuard.from_dict(_wireguard)

        egress = cls(
            created_at=created_at,
            icmp_enabled=icmp_enabled,
            id=id,
            labels=labels,
            name=name,
            protocol=protocol,
            revision=revision,
            udp_enabled=udp_enabled,
            updated_at=updated_at,
            zone=zone,
            shadowsocks=shadowsocks,
            socks5=socks5,
            wireguard=wireguard,
        )

        egress.additional_properties = d
        return egress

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
