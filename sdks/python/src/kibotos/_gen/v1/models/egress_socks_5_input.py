from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.egress_tls_input import EgressTLSInput


T = TypeVar("T", bound="EgressSocks5Input")


@_attrs_define
class EgressSocks5Input:
    """The SOCKS5 server to use.

    Attributes:
        address (str): Address of the server as `host:port`. It must be public: private, loopback, link-local and other
            special-purpose addresses are refused, as is a host name that resolves to one. Example: proxy.example.com:1080.
        password (None | str | Unset): Password to authenticate with, at most 255 bytes. It is never returned, so send
            it again whenever you replace the configuration.
        tls (EgressTLSInput | None | Unset): TLS settings. Omit it, or send null, to connect without TLS.
        username (None | str | Unset): User name to authenticate with, at most 255 bytes. Example: kibotos.
    """

    address: str
    password: None | str | Unset = UNSET
    tls: EgressTLSInput | None | Unset = UNSET
    username: None | str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.egress_tls_input import EgressTLSInput  # noqa: PLC0415

        address = self.address

        password: None | str | Unset
        if isinstance(self.password, Unset):
            password = UNSET
        else:
            password = self.password

        tls: dict[str, Any] | None | Unset
        if isinstance(self.tls, Unset):
            tls = UNSET
        elif isinstance(self.tls, EgressTLSInput):
            tls = self.tls.to_dict()
        else:
            tls = self.tls

        username: None | str | Unset
        if isinstance(self.username, Unset):
            username = UNSET
        else:
            username = self.username

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "address": address,
            }
        )
        if password is not UNSET:
            field_dict["password"] = password
        if tls is not UNSET:
            field_dict["tls"] = tls
        if username is not UNSET:
            field_dict["username"] = username

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.egress_tls_input import EgressTLSInput  # noqa: PLC0415

        d = dict(src_dict)
        address = d.pop("address")

        def _parse_password(data: object) -> None | str | Unset:
            if data is None:
                return data
            if isinstance(data, Unset):
                return data
            return cast(None | str | Unset, data)

        password = _parse_password(d.pop("password", UNSET))

        def _parse_tls(data: object) -> EgressTLSInput | None | Unset:
            if data is None:
                return data
            if isinstance(data, Unset):
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                tls_type_0 = EgressTLSInput.from_dict(data)

                return tls_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(EgressTLSInput | None | Unset, data)

        tls = _parse_tls(d.pop("tls", UNSET))

        def _parse_username(data: object) -> None | str | Unset:
            if data is None:
                return data
            if isinstance(data, Unset):
                return data
            return cast(None | str | Unset, data)

        username = _parse_username(d.pop("username", UNSET))

        egress_socks_5_input = cls(
            address=address,
            password=password,
            tls=tls,
            username=username,
        )

        egress_socks_5_input.additional_properties = d
        return egress_socks_5_input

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
