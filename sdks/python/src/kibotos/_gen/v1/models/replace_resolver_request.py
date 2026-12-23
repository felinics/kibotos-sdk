from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.resolver_protocol import ResolverProtocol, check_resolver_protocol

if TYPE_CHECKING:
    from ..models.resolver_address import ResolverAddress
    from ..models.resolver_https import ResolverHTTPS


T = TypeVar("T", bound="ReplaceResolverRequest")


@_attrs_define(kw_only=True)
class ReplaceResolverRequest:
    """The complete new configuration of a resolver.

    Attributes:
        https (None | ResolverHTTPS): DNS-over-HTTPS server. Required when `protocol` is `https`, and rejected
            otherwise.
        protocol (ResolverProtocol | str):
        tcp (None | ResolverAddress): DNS server for queries over TCP. Required when `protocol` is `tcp`, and rejected
            otherwise.
        tls (None | ResolverAddress): DNS-over-TLS server. Required when `protocol` is `tls`, and rejected otherwise.
        udp (None | ResolverAddress): DNS server for queries over UDP. Required when `protocol` is `udp`, and rejected
            otherwise.
    """

    protocol: ResolverProtocol | str
    https: None | ResolverHTTPS = None
    tcp: None | ResolverAddress = None
    tls: None | ResolverAddress = None
    udp: None | ResolverAddress = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.resolver_address import ResolverAddress  # noqa: PLC0415
        from ..models.resolver_https import ResolverHTTPS  # noqa: PLC0415

        https: dict[str, Any] | None
        if isinstance(self.https, ResolverHTTPS):
            https = self.https.to_dict()
        else:
            https = self.https

        protocol: str
        if isinstance(self.protocol, str):
            protocol = self.protocol
        else:
            protocol = self.protocol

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

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "protocol": protocol,
            }
        )
        if https is not None:
            field_dict["https"] = https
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

        d = dict(src_dict)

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

        replace_resolver_request = cls(
            https=https,
            protocol=protocol,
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
