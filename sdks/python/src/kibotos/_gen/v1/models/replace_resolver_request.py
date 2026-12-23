from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.resolver_protocol import ResolverProtocol, check_resolver_protocol
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.resolver_address import ResolverAddress
    from ..models.resolver_https import ResolverHTTPS


T = TypeVar("T", bound="ReplaceResolverRequest")


@_attrs_define
class ReplaceResolverRequest:
    """The complete new configuration of a resolver.

    Attributes:
        protocol (ResolverProtocol | str):
        https (ResolverHTTPS | Unset): Address of a DNS-over-HTTPS server.
        tcp (ResolverAddress | Unset): Address of a DNS server.
        tls (ResolverAddress | Unset): Address of a DNS server.
        udp (ResolverAddress | Unset): Address of a DNS server.
    """

    protocol: ResolverProtocol | str
    https: ResolverHTTPS | Unset = UNSET
    tcp: ResolverAddress | Unset = UNSET
    tls: ResolverAddress | Unset = UNSET
    udp: ResolverAddress | Unset = UNSET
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
                "protocol": protocol,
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

        replace_resolver_request = cls(
            protocol=protocol,
            https=https,
            tcp=tcp,
            tls=tls,
            udp=udp,
        )

        replace_resolver_request.additional_properties = d
        return replace_resolver_request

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
