from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define

from ..models.loopback_address_family import LoopbackAddressFamily, check_loopback_address_family
from ..types import UNSET, Unset

T = TypeVar("T", bound="ServiceTarget")


@_attrs_define
class ServiceTarget:
    """A service in the workspace to connect to. Set tcp_family and tcp_port for a loopback TCP port, or unix_path for a
    Unix socket.

        Attributes:
            tcp_family (LoopbackAddressFamily | str | Unset):
            tcp_port (int | Unset): TCP port the service listens on. Example: 5432.
            unix_path (str | Unset): Absolute path of the Unix socket the service listens on, at most 107 bytes. The socket
                must be below `/run/kibotos/services`, belong to `root:root` and have mode `0600`; the connection is refused
                otherwise. It cannot be combined with the TCP fields.
    """

    tcp_family: LoopbackAddressFamily | str | Unset = UNSET
    tcp_port: int | Unset = UNSET
    unix_path: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        tcp_family: str | Unset
        if isinstance(self.tcp_family, Unset):
            tcp_family = UNSET
        elif isinstance(self.tcp_family, str):
            tcp_family = self.tcp_family
        else:
            tcp_family = self.tcp_family

        tcp_port = self.tcp_port

        unix_path = self.unix_path

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if tcp_family is not UNSET:
            field_dict["tcp_family"] = tcp_family
        if tcp_port is not UNSET:
            field_dict["tcp_port"] = tcp_port
        if unix_path is not UNSET:
            field_dict["unix_path"] = unix_path

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_tcp_family(data: object) -> LoopbackAddressFamily | str | Unset:
            if isinstance(data, Unset):
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                tcp_family_type_0 = check_loopback_address_family(data)

                return tcp_family_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(LoopbackAddressFamily | str | Unset, data)

        tcp_family = _parse_tcp_family(d.pop("tcp_family", UNSET))

        tcp_port = d.pop("tcp_port", UNSET)

        unix_path = d.pop("unix_path", UNSET)

        service_target = cls(
            tcp_family=tcp_family,
            tcp_port=tcp_port,
            unix_path=unix_path,
        )

        return service_target
