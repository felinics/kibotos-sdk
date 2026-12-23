from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.resolver_protocol import ResolverProtocol, check_resolver_protocol

if TYPE_CHECKING:
    from ..models.resolver_address import ResolverAddress
    from ..models.resolver_https import ResolverHTTPS
    from ..models.resolver_labels import ResolverLabels


T = TypeVar("T", bound="Resolver")


@_attrs_define(kw_only=True)
class Resolver:
    """A DNS server of the organization that workspaces can use.

    Attributes:
        created_at (datetime.datetime): When the resolver was created.
        https (None | ResolverHTTPS): DNS-over-HTTPS server. Present only when `protocol` is `https`.
        id (str): Identifier of the resolver. Example: rsv_01jd8k3m9qv7x2n4p6r8t0w2z2.
        labels (ResolverLabels): Your own key-value pairs, for filtering and bookkeeping. At most 64.
        name (None | str): Display name. It does not have to be unique. Null when not set. Example: corp-dns.
        protocol (ResolverProtocol | str):
        revision (int): Number that goes up by one each time the configuration is replaced. Example: 1.
        tcp (None | ResolverAddress): DNS server for queries over TCP. Present only when `protocol` is `tcp`.
        tls (None | ResolverAddress): DNS-over-TLS server. Present only when `protocol` is `tls`.
        udp (None | ResolverAddress): DNS server for queries over UDP. Present only when `protocol` is `udp`.
        updated_at (datetime.datetime): When the resolver last changed.
        zone (str): Zone the resolver is in. Only workspaces in this zone can use it. Example: global-1.
    """

    created_at: datetime.datetime
    id: str
    labels: ResolverLabels
    protocol: ResolverProtocol | str
    revision: int
    updated_at: datetime.datetime
    zone: str
    https: None | ResolverHTTPS = None
    name: None | str = None
    tcp: None | ResolverAddress = None
    tls: None | ResolverAddress = None
    udp: None | ResolverAddress = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.resolver_address import ResolverAddress  # noqa: PLC0415
        from ..models.resolver_https import ResolverHTTPS  # noqa: PLC0415

        created_at = self.created_at.isoformat()

        https: dict[str, Any] | None
        if isinstance(self.https, ResolverHTTPS):
            https = self.https.to_dict()
        else:
            https = self.https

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

        tcp: dict[str, Any] | None
        if isinstance(self.tcp, ResolverAddress):
            tcp = self.tcp.to_dict()
        else:
            tcp = self.tcp

        tls: dict[str, Any] | None
        if isinstance(self.tls, ResolverAddress):
            tls = self.tls.to_dict()
        else:
            tls = self.tls

        udp: dict[str, Any] | None
        if isinstance(self.udp, ResolverAddress):
            udp = self.udp.to_dict()
        else:
            udp = self.udp

        updated_at = self.updated_at.isoformat()

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "created_at": created_at,
                "id": id,
                "labels": labels,
                "protocol": protocol,
                "revision": revision,
                "updated_at": updated_at,
                "zone": zone,
            }
        )
        if https is not None:
            field_dict["https"] = https
        if name is not None:
            field_dict["name"] = name
        if tcp is not None:
            field_dict["tcp"] = tcp
        if tls is not None:
            field_dict["tls"] = tls
        if udp is not None:
            field_dict["udp"] = udp

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.resolver_address import ResolverAddress  # noqa: PLC0415
        from ..models.resolver_https import ResolverHTTPS  # noqa: PLC0415
        from ..models.resolver_labels import ResolverLabels  # noqa: PLC0415

        d = dict(src_dict)
        created_at = datetime.datetime.fromisoformat(d.pop("created_at"))

        def _parse_https(data: object) -> None | ResolverHTTPS:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                https_type_0 = ResolverHTTPS.from_dict(data)

                return https_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | ResolverHTTPS, data)

        https = _parse_https(d.pop("https", None))

        id = d.pop("id")

        labels = ResolverLabels.from_dict(d.pop("labels"))

        def _parse_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        name = _parse_name(d.pop("name", None))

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

        def _parse_tcp(data: object) -> None | ResolverAddress:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                tcp_type_0 = ResolverAddress.from_dict(data)

                return tcp_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | ResolverAddress, data)

        tcp = _parse_tcp(d.pop("tcp", None))

        def _parse_tls(data: object) -> None | ResolverAddress:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                tls_type_0 = ResolverAddress.from_dict(data)

                return tls_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | ResolverAddress, data)

        tls = _parse_tls(d.pop("tls", None))

        def _parse_udp(data: object) -> None | ResolverAddress:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                udp_type_0 = ResolverAddress.from_dict(data)

                return udp_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | ResolverAddress, data)

        udp = _parse_udp(d.pop("udp", None))

        updated_at = datetime.datetime.fromisoformat(d.pop("updated_at"))

        zone = d.pop("zone")

        resolver = cls(
            created_at=created_at,
            https=https,
            id=id,
            labels=labels,
            name=name,
            protocol=protocol,
            revision=revision,
            tcp=tcp,
            tls=tls,
            udp=udp,
            updated_at=updated_at,
            zone=zone,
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
