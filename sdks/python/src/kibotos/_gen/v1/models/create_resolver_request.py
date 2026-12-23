from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.resolver_protocol import ResolverProtocol, check_resolver_protocol

if TYPE_CHECKING:
    from ..models.create_resolver_request_labels_type_0 import (
        CreateResolverRequestLabelsType0,
    )
    from ..models.resolver_address import ResolverAddress
    from ..models.resolver_https import ResolverHTTPS


T = TypeVar("T", bound="CreateResolverRequest")


@_attrs_define(kw_only=True)
class CreateResolverRequest:
    """Describes the resolver to create.

    Attributes:
        https (None | ResolverHTTPS): DNS-over-HTTPS server. Required when `protocol` is `https`, and rejected
            otherwise.
        labels (CreateResolverRequestLabelsType0 | None): Your own key-value pairs: at most 64. Keys have 1 to 63
            lowercase letters, digits, `-`, `_` or `.`; values have at most 63 letters, digits, `-`, `_` or `.` and may be
            empty. Both start and end with a letter or digit.
        name (None | str): Display name. It does not have to be unique. Example: corp-dns.
        protocol (ResolverProtocol | str):
        tcp (None | ResolverAddress): DNS server for queries over TCP. Required when `protocol` is `tcp`, and rejected
            otherwise.
        tls (None | ResolverAddress): DNS-over-TLS server. Required when `protocol` is `tls`, and rejected otherwise.
        udp (None | ResolverAddress): DNS server for queries over UDP. Required when `protocol` is `udp`, and rejected
            otherwise.
        zone (None | str): Zone to create it in. Defaults to the default zone of the organization. Example: global-1.
    """

    protocol: ResolverProtocol | str
    https: None | ResolverHTTPS = None
    labels: CreateResolverRequestLabelsType0 | None = None
    name: None | str = None
    tcp: None | ResolverAddress = None
    tls: None | ResolverAddress = None
    udp: None | ResolverAddress = None
    zone: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.create_resolver_request_labels_type_0 import (
            CreateResolverRequestLabelsType0,  # noqa: PLC0415
        )
        from ..models.resolver_address import ResolverAddress  # noqa: PLC0415
        from ..models.resolver_https import ResolverHTTPS  # noqa: PLC0415

        https: dict[str, Any] | None
        if isinstance(self.https, ResolverHTTPS):
            https = self.https.to_dict()
        else:
            https = self.https

        labels: dict[str, Any] | None
        if isinstance(self.labels, CreateResolverRequestLabelsType0):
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

        zone: None | str
        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "protocol": protocol,
            }
        )
        if https is not None:
            field_dict["https"] = https
        if labels is not None:
            field_dict["labels"] = labels
        if name is not None:
            field_dict["name"] = name
        if tcp is not None:
            field_dict["tcp"] = tcp
        if tls is not None:
            field_dict["tls"] = tls
        if udp is not None:
            field_dict["udp"] = udp
        if zone is not None:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.create_resolver_request_labels_type_0 import (
            CreateResolverRequestLabelsType0,  # noqa: PLC0415
        )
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

        def _parse_labels(data: object) -> CreateResolverRequestLabelsType0 | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                labels_type_0 = CreateResolverRequestLabelsType0.from_dict(data)

                return labels_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(CreateResolverRequestLabelsType0 | None, data)

        labels = _parse_labels(d.pop("labels", None))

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

        def _parse_zone(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        zone = _parse_zone(d.pop("zone", None))

        create_resolver_request = cls(
            https=https,
            labels=labels,
            name=name,
            protocol=protocol,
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
