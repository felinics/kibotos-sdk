from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.resolver_protocol import ResolverProtocol, check_resolver_protocol
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.resolver_address import ResolverAddress
    from ..models.resolver_https import ResolverHTTPS
    from ..models.resolver_labels import ResolverLabels


T = TypeVar("T", bound="Resolver")


@_attrs_define
class Resolver:
    """A DNS server of the organization that workspaces can use.

    Attributes:
        created_at (datetime.datetime): When the resolver was created.
        id (str): Identifier of the resolver. Example: rsv_01jd8k3m9qv7x2n4p6r8t0w2z2.
        labels (ResolverLabels): Your own key-value pairs, for filtering and bookkeeping. At most 64.
        name (None | str): Display name. It does not have to be unique. Null when not set. Example: corp-dns.
        protocol (ResolverProtocol | str):
        revision (int): Number that goes up by one each time the configuration is replaced. Example: 1.
        updated_at (datetime.datetime): When the resolver last changed.
        zone (str): Zone the resolver is in. Only workspaces in this zone can use it. Example: global-1.
        https (ResolverHTTPS | Unset): Address of a DNS-over-HTTPS server.
        tcp (ResolverAddress | Unset): Address of a DNS server.
        tls (ResolverAddress | Unset): Address of a DNS server.
        udp (ResolverAddress | Unset): Address of a DNS server.
    """

    created_at: datetime.datetime
    id: str
    labels: ResolverLabels
    name: None | str
    protocol: ResolverProtocol | str
    revision: int
    updated_at: datetime.datetime
    zone: str
    https: ResolverHTTPS | Unset = UNSET
    tcp: ResolverAddress | Unset = UNSET
    tls: ResolverAddress | Unset = UNSET
    udp: ResolverAddress | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        created_at = self.created_at.isoformat()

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

        updated_at = self.updated_at.isoformat()

        zone = self.zone

        https: dict[str, Any] | Unset = UNSET
        if not isinstance(self.https, Unset):
            https = self.https.to_dict()

        tcp: dict[str, Any] | Unset = UNSET
        if not isinstance(self.tcp, Unset):
            tcp = self.tcp.to_dict()

        tls: dict[str, Any] | Unset = UNSET
        if not isinstance(self.tls, Unset):
            tls = self.tls.to_dict()

        udp: dict[str, Any] | Unset = UNSET
        if not isinstance(self.udp, Unset):
            udp = self.udp.to_dict()

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "created_at": created_at,
                "id": id,
                "labels": labels,
                "name": name,
                "protocol": protocol,
                "revision": revision,
                "updated_at": updated_at,
                "zone": zone,
            }
        )
        if https is not UNSET:
            field_dict["https"] = https
        if tcp is not UNSET:
            field_dict["tcp"] = tcp
        if tls is not UNSET:
            field_dict["tls"] = tls
        if udp is not UNSET:
            field_dict["udp"] = udp

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.resolver_address import ResolverAddress  # noqa: PLC0415
        from ..models.resolver_https import ResolverHTTPS  # noqa: PLC0415
        from ..models.resolver_labels import ResolverLabels  # noqa: PLC0415

        d = dict(src_dict)
        created_at = datetime.datetime.fromisoformat(d.pop("created_at"))

        id = d.pop("id")

        labels = ResolverLabels.from_dict(d.pop("labels"))

        def _parse_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        name = _parse_name(d.pop("name"))

        def _parse_protocol(data: object) -> ResolverProtocol | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                protocol_type_0 = check_resolver_protocol(data)

                return protocol_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(ResolverProtocol | str, data)

        protocol = _parse_protocol(d.pop("protocol"))

        revision = d.pop("revision")

        updated_at = datetime.datetime.fromisoformat(d.pop("updated_at"))

        zone = d.pop("zone")

        _https = d.pop("https", UNSET)
        https: ResolverHTTPS | Unset
        if isinstance(_https, Unset):
            https = UNSET
        else:
            https = ResolverHTTPS.from_dict(_https)

        _tcp = d.pop("tcp", UNSET)
        tcp: ResolverAddress | Unset
        if isinstance(_tcp, Unset):
            tcp = UNSET
        else:
            tcp = ResolverAddress.from_dict(_tcp)

        _tls = d.pop("tls", UNSET)
        tls: ResolverAddress | Unset
        if isinstance(_tls, Unset):
            tls = UNSET
        else:
            tls = ResolverAddress.from_dict(_tls)

        _udp = d.pop("udp", UNSET)
        udp: ResolverAddress | Unset
        if isinstance(_udp, Unset):
            udp = UNSET
        else:
            udp = ResolverAddress.from_dict(_udp)

        resolver = cls(
            created_at=created_at,
            id=id,
            labels=labels,
            name=name,
            protocol=protocol,
            revision=revision,
            updated_at=updated_at,
            zone=zone,
            https=https,
            tcp=tcp,
            tls=tls,
            udp=udp,
        )

        resolver.additional_properties = d
        return resolver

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
