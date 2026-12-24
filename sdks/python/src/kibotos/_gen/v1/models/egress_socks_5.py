from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.egress_tls import EgressTLS


T = TypeVar("T", bound="EgressSocks5")


@_attrs_define(kw_only=True)
class EgressSocks5:
    """A SOCKS5 server. The password is never returned.

    Attributes:
        address (str): Address of the server as `host:port`. Example: proxy.example.com:1080.
        tls (EgressTLS | None): TLS settings. Null when the connection does not use TLS.
        username (None | str): User name to authenticate with. Null when there is none. Example: kibotos.
    """

    address: str
    tls: EgressTLS | None = None
    username: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.egress_tls import EgressTLS  # noqa: PLC0415

        address = self.address

        tls: dict[str, Any] | None
        if isinstance(self.tls, EgressTLS):
            tls = self.tls.to_dict()
        else:
            tls = self.tls

        username: None | str
        username = self.username

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "address": address,
            }
        )
        if tls is not None:
            field_dict["tls"] = tls
        if username is not None:
            field_dict["username"] = username

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.egress_tls import EgressTLS  # noqa: PLC0415

        d = dict(src_dict)
        address = d.pop("address")

        def _parse_tls(data: object) -> EgressTLS | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                tls_type_0 = EgressTLS.from_dict(data)

                return tls_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(EgressTLS | None, data)

        tls = _parse_tls(d.pop("tls", None))

        def _parse_username(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        username = _parse_username(d.pop("username", None))

        egress_socks_5 = cls(
            address=address,
            tls=tls,
            username=username,
        )

        egress_socks_5.additional_properties = d
        return egress_socks_5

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
