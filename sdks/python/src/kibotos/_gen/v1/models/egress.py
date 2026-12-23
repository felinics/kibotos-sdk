from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.egress_protocol import EgressProtocol, check_egress_protocol

if TYPE_CHECKING:
    from ..models.egress_labels import EgressLabels
    from ..models.egress_shadowsocks import EgressShadowsocks
    from ..models.egress_socks_5 import EgressSocks5
    from ..models.egress_wire_guard import EgressWireGuard


T = TypeVar("T", bound="Egress")


@_attrs_define(kw_only=True)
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
        shadowsocks (EgressShadowsocks | None): Shadowsocks server. Present only when `protocol` is `shadowsocks`.
        socks5 (EgressSocks5 | None): SOCKS5 server. Present only when `protocol` is `socks5`.
        udp_enabled (bool): Whether UDP traffic to the destinations in a network policy, including queries to a `udp`
            resolver, goes through this egress. With SOCKS5 the UDP datagrams travel unencrypted, even when TLS is on.
            Example: True.
        updated_at (datetime.datetime): When the egress last changed.
        wireguard (EgressWireGuard | None): WireGuard tunnel. Present only when `protocol` is `wireguard`.
        zone (str): Zone the egress is in. Only workspaces in this zone can use it. Example: global-1.
    """

    created_at: datetime.datetime
    icmp_enabled: bool
    id: str
    labels: EgressLabels
    protocol: EgressProtocol | str
    revision: int
    udp_enabled: bool
    updated_at: datetime.datetime
    zone: str
    name: None | str = None
    shadowsocks: EgressShadowsocks | None = None
    socks5: EgressSocks5 | None = None
    wireguard: EgressWireGuard | None = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.egress_shadowsocks import EgressShadowsocks  # noqa: PLC0415
        from ..models.egress_socks_5 import EgressSocks5  # noqa: PLC0415
        from ..models.egress_wire_guard import EgressWireGuard  # noqa: PLC0415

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

        shadowsocks: dict[str, Any] | None
        if isinstance(self.shadowsocks, EgressShadowsocks):
            shadowsocks = self.shadowsocks.to_dict()
        else:
            shadowsocks = self.shadowsocks

        socks5: dict[str, Any] | None
        if isinstance(self.socks5, EgressSocks5):
            socks5 = self.socks5.to_dict()
        else:
            socks5 = self.socks5

        udp_enabled = self.udp_enabled

        updated_at = self.updated_at.isoformat()

        wireguard: dict[str, Any] | None
        if isinstance(self.wireguard, EgressWireGuard):
            wireguard = self.wireguard.to_dict()
        else:
            wireguard = self.wireguard

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "created_at": created_at,
                "icmp_enabled": icmp_enabled,
                "id": id,
                "labels": labels,
                "protocol": protocol,
                "revision": revision,
                "udp_enabled": udp_enabled,
                "updated_at": updated_at,
                "zone": zone,
            }
        )
        if name is not None:
            field_dict["name"] = name
        if shadowsocks is not None:
            field_dict["shadowsocks"] = shadowsocks
        if socks5 is not None:
            field_dict["socks5"] = socks5
        if wireguard is not None:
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

        revision = d.pop("revision")

        def _parse_shadowsocks(data: object) -> EgressShadowsocks | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                shadowsocks_type_0 = EgressShadowsocks.from_dict(data)

                return shadowsocks_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(EgressShadowsocks | None, data)

        shadowsocks = _parse_shadowsocks(d.pop("shadowsocks", None))

        def _parse_socks5(data: object) -> EgressSocks5 | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                socks5_type_0 = EgressSocks5.from_dict(data)

                return socks5_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(EgressSocks5 | None, data)

        socks5 = _parse_socks5(d.pop("socks5", None))

        udp_enabled = d.pop("udp_enabled")

        updated_at = datetime.datetime.fromisoformat(d.pop("updated_at"))

        def _parse_wireguard(data: object) -> EgressWireGuard | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                wireguard_type_0 = EgressWireGuard.from_dict(data)

                return wireguard_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(EgressWireGuard | None, data)

        wireguard = _parse_wireguard(d.pop("wireguard", None))

        zone = d.pop("zone")

        egress = cls(
            created_at=created_at,
            icmp_enabled=icmp_enabled,
            id=id,
            labels=labels,
            name=name,
            protocol=protocol,
            revision=revision,
            shadowsocks=shadowsocks,
            socks5=socks5,
            udp_enabled=udp_enabled,
            updated_at=updated_at,
            wireguard=wireguard,
            zone=zone,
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
