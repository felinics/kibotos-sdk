from __future__ import annotations

from collections.abc import Mapping
from typing import Any

from ..._convert import (
    OMIT,
    Omit,
    given,
    nullable,
    optional,
    protocol_of,
    request_key,
    with_labels,
)
from ..._gen.v1.api.egresses import (
    create_egress,
    delete_egress,
    get_egress,
    list_egresses,
    replace_egress,
    update_egress,
)
from ..._gen.v1.models.create_egress_request import CreateEgressRequest
from ..._gen.v1.models.create_egress_request_labels_type_0 import CreateEgressRequestLabelsType0
from ..._gen.v1.models.egress import Egress
from ..._gen.v1.models.egress_protocol import EgressProtocol
from ..._gen.v1.models.egress_shadowsocks_input import EgressShadowsocksInput
from ..._gen.v1.models.egress_socks_5_input import EgressSocks5Input
from ..._gen.v1.models.egress_wire_guard_input import EgressWireGuardInput
from ..._gen.v1.models.replace_egress_request import ReplaceEgressRequest
from ..._gen.v1.models.update_egress_request import UpdateEgressRequest
from ..._gen.v1.models.update_egress_request_labels_type_0 import UpdateEgressRequestLabelsType0
from ..._pages import Page
from ..http import AsyncHTTP
from ..pages import AsyncItems


class AsyncEgresses:
    """Proxies and tunnels that workspaces can send traffic through: ``client.egresses``."""

    def __init__(self, http: AsyncHTTP) -> None:
        self._http = http

    async def create(
        self,
        *,
        socks5: EgressSocks5Input | Mapping[str, Any] | None = None,
        wireguard: EgressWireGuardInput | Mapping[str, Any] | None = None,
        shadowsocks: EgressShadowsocksInput | Mapping[str, Any] | None = None,
        protocol: EgressProtocol | str | None = None,
        udp_enabled: bool | None = None,
        icmp_enabled: bool | None = None,
        name: str | None = None,
        zone: str | None = None,
        labels: Mapping[str, str] | None = None,
        idempotency_key: str | None = None,
    ) -> Egress:
        """Creates an egress. Pass the settings of one protocol."""
        body = CreateEgressRequest(
            protocol=protocol_of(
                protocol, socks5=socks5, wireguard=wireguard, shadowsocks=shadowsocks
            ),
            socks5=optional(EgressSocks5Input, socks5),
            wireguard=optional(EgressWireGuardInput, wireguard),
            shadowsocks=optional(EgressShadowsocksInput, shadowsocks),
            udp_enabled=udp_enabled,
            icmp_enabled=icmp_enabled,
            name=name,
            zone=zone,
            labels=optional(CreateEgressRequestLabelsType0, labels),
        )
        return await self._http.call(
            create_egress._get_kwargs(body=body, idempotency_key=request_key(idempotency_key)),
            create_egress._parse_response,
        )

    async def get(self, id: str) -> Egress:
        return await self._http.call(get_egress._get_kwargs(id), get_egress._parse_response)

    async def list(
        self,
        *,
        zone: str | None = None,
        labels: Mapping[str, str] | None = None,
        limit: int | None = None,
        page_token: str | None = None,
    ) -> Page[Egress]:
        """Lists egresses, those that match all of the filters."""
        request = list_egresses._get_kwargs(
            zone=given(zone), limit=given(limit), page_token=given(page_token)
        )
        page = await self._http.call(with_labels(request, labels), list_egresses._parse_response)
        return Page(page.data, page.next_page_token, page.unavailable_zones)

    def iterate(
        self,
        *,
        zone: str | None = None,
        labels: Mapping[str, str] | None = None,
        page_size: int | None = None,
    ) -> AsyncItems[Egress]:
        """All egresses that match, page by page."""
        return AsyncItems(
            lambda token: self.list(zone=zone, labels=labels, limit=page_size, page_token=token)
        )

    async def update(
        self,
        id: str,
        *,
        name: str | Omit | None = OMIT,
        labels: Mapping[str, str | None] | None = None,
    ) -> Egress:
        """Changes the name, which None removes, and the given labels. None deletes a label."""
        body = UpdateEgressRequest(
            name=nullable(name), labels=optional(UpdateEgressRequestLabelsType0, labels)
        )
        return await self._http.call(
            update_egress._get_kwargs(id, body=body), update_egress._parse_response
        )

    async def replace(
        self,
        id: str,
        *,
        socks5: EgressSocks5Input | Mapping[str, Any] | None = None,
        wireguard: EgressWireGuardInput | Mapping[str, Any] | None = None,
        shadowsocks: EgressShadowsocksInput | Mapping[str, Any] | None = None,
        protocol: EgressProtocol | str | None = None,
        udp_enabled: bool | None = None,
        icmp_enabled: bool | None = None,
        drain_seconds: int | None = None,
        idempotency_key: str | None = None,
    ) -> Egress:
        """Replaces all of the settings, credentials included.

        Existing connections go on for ``drain_seconds``.
        """
        body = ReplaceEgressRequest(
            protocol=protocol_of(
                protocol, socks5=socks5, wireguard=wireguard, shadowsocks=shadowsocks
            ),
            socks5=optional(EgressSocks5Input, socks5),
            wireguard=optional(EgressWireGuardInput, wireguard),
            shadowsocks=optional(EgressShadowsocksInput, shadowsocks),
            udp_enabled=udp_enabled,
            icmp_enabled=icmp_enabled,
            drain_seconds=drain_seconds,
        )
        return await self._http.call(
            replace_egress._get_kwargs(id, body=body, idempotency_key=request_key(idempotency_key)),
            replace_egress._parse_response,
        )

    async def delete(self, id: str) -> None:
        """Deletes an egress that no workspace uses."""
        await self._http.call(delete_egress._get_kwargs(id), delete_egress._parse_response)
