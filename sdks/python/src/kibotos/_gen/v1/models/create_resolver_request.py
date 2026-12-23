from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.resolver_protocol import ResolverProtocol, check_resolver_protocol
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.create_resolver_request_labels import CreateResolverRequestLabels
    from ..models.resolver_address import ResolverAddress
    from ..models.resolver_https import ResolverHTTPS


T = TypeVar("T", bound="CreateResolverRequest")


@_attrs_define
class CreateResolverRequest:
    """Describes the resolver to create.

    Attributes:
        protocol (ResolverProtocol | str):
        https (ResolverHTTPS | Unset): Address of a DNS-over-HTTPS server.
        labels (CreateResolverRequestLabels | Unset): Your own key-value pairs: at most 64. Keys have 1 to 63 lowercase
            letters, digits, `-`, `_` or `.`; values have at most 63 letters, digits, `-`, `_` or `.` and may be empty. Both
            start and end with a letter or digit.
        name (str | Unset): Display name. It does not have to be unique. Example: corp-dns.
        tcp (ResolverAddress | Unset): Address of a DNS server.
        tls (ResolverAddress | Unset): Address of a DNS server.
        udp (ResolverAddress | Unset): Address of a DNS server.
        zone (str | Unset): Zone to create it in. Defaults to the default zone of the organization. Example: global-1.
    """

    protocol: ResolverProtocol | str
    https: ResolverHTTPS | Unset = UNSET
    labels: CreateResolverRequestLabels | Unset = UNSET
    name: str | Unset = UNSET
    tcp: ResolverAddress | Unset = UNSET
    tls: ResolverAddress | Unset = UNSET
    udp: ResolverAddress | Unset = UNSET
    zone: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        protocol: str
        if isinstance(self.protocol, str):
            protocol = self.protocol
        else:
            protocol = self.protocol

        https: dict[str, Any] | Unset = UNSET
        if not isinstance(self.https, Unset):
            https = self.https.to_dict()

        labels: dict[str, Any] | Unset = UNSET
        if not isinstance(self.labels, Unset):
            labels = self.labels.to_dict()

        name = self.name

        tcp: dict[str, Any] | Unset = UNSET
        if not isinstance(self.tcp, Unset):
            tcp = self.tcp.to_dict()

        tls: dict[str, Any] | Unset = UNSET
        if not isinstance(self.tls, Unset):
            tls = self.tls.to_dict()

        udp: dict[str, Any] | Unset = UNSET
        if not isinstance(self.udp, Unset):
            udp = self.udp.to_dict()

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "protocol": protocol,
            }
        )
        if https is not UNSET:
            field_dict["https"] = https
        if labels is not UNSET:
            field_dict["labels"] = labels
        if name is not UNSET:
            field_dict["name"] = name
        if tcp is not UNSET:
            field_dict["tcp"] = tcp
        if tls is not UNSET:
            field_dict["tls"] = tls
        if udp is not UNSET:
            field_dict["udp"] = udp
        if zone is not UNSET:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.create_resolver_request_labels import (
            CreateResolverRequestLabels,  # noqa: PLC0415
        )
        from ..models.resolver_address import ResolverAddress  # noqa: PLC0415
        from ..models.resolver_https import ResolverHTTPS  # noqa: PLC0415

        d = dict(src_dict)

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

        _https = d.pop("https", UNSET)
        https: ResolverHTTPS | Unset
        if isinstance(_https, Unset):
            https = UNSET
        else:
            https = ResolverHTTPS.from_dict(_https)

        _labels = d.pop("labels", UNSET)
        labels: CreateResolverRequestLabels | Unset
        if isinstance(_labels, Unset):
            labels = UNSET
        else:
            labels = CreateResolverRequestLabels.from_dict(_labels)

        name = d.pop("name", UNSET)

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

        zone = d.pop("zone", UNSET)

        create_resolver_request = cls(
            protocol=protocol,
            https=https,
            labels=labels,
            name=name,
            tcp=tcp,
            tls=tls,
            udp=udp,
            zone=zone,
        )

        create_resolver_request.additional_properties = d
        return create_resolver_request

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
