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
from ..._gen.v1.api.resolvers import (
    create_resolver,
    delete_resolver,
    get_resolver,
    list_resolvers,
    replace_resolver,
    update_resolver,
)
from ..._gen.v1.models.create_resolver_request import CreateResolverRequest
from ..._gen.v1.models.create_resolver_request_labels_type_0 import (
    CreateResolverRequestLabelsType0,
)
from ..._gen.v1.models.replace_resolver_request import ReplaceResolverRequest
from ..._gen.v1.models.resolver import Resolver
from ..._gen.v1.models.resolver_address import ResolverAddress
from ..._gen.v1.models.resolver_https import ResolverHTTPS
from ..._gen.v1.models.resolver_protocol import ResolverProtocol
from ..._gen.v1.models.update_resolver_request import UpdateResolverRequest
from ..._gen.v1.models.update_resolver_request_labels_type_0 import (
    UpdateResolverRequestLabelsType0,
)
from ..._pages import Page
from ..http import AsyncHTTP
from ..pages import AsyncItems


class AsyncResolvers:
    """DNS servers that workspaces can use: ``client.resolvers``."""

    def __init__(self, http: AsyncHTTP) -> None:
        self._http = http

    async def create(
        self,
        *,
        udp: ResolverAddress | Mapping[str, Any] | None = None,
        tcp: ResolverAddress | Mapping[str, Any] | None = None,
        tls: ResolverAddress | Mapping[str, Any] | None = None,
        https: ResolverHTTPS | Mapping[str, Any] | None = None,
        protocol: ResolverProtocol | str | None = None,
        name: str | None = None,
        zone: str | None = None,
        labels: Mapping[str, str] | None = None,
        idempotency_key: str | None = None,
    ) -> Resolver:
        """Creates a resolver. Pass the settings of one protocol."""
        body = CreateResolverRequest(
            protocol=protocol_of(protocol, udp=udp, tcp=tcp, tls=tls, https=https),
            udp=optional(ResolverAddress, udp),
            tcp=optional(ResolverAddress, tcp),
            tls=optional(ResolverAddress, tls),
            https=optional(ResolverHTTPS, https),
            name=name,
            zone=zone,
            labels=optional(CreateResolverRequestLabelsType0, labels),
        )
        return await self._http.call(
            create_resolver._get_kwargs(body=body, idempotency_key=request_key(idempotency_key)),
            create_resolver._parse_response,
        )

    async def get(self, id: str) -> Resolver:
        return await self._http.call(get_resolver._get_kwargs(id), get_resolver._parse_response)

    async def list(
        self,
        *,
        zone: str | None = None,
        labels: Mapping[str, str] | None = None,
        limit: int | None = None,
        page_token: str | None = None,
    ) -> Page[Resolver]:
        """Lists resolvers, those that match all of the filters."""
        request = list_resolvers._get_kwargs(
            zone=given(zone), limit=given(limit), page_token=given(page_token)
        )
        page = await self._http.call(with_labels(request, labels), list_resolvers._parse_response)
        return Page(page.data, page.next_page_token, page.unavailable_zones)

    def iterate(
        self,
        *,
        zone: str | None = None,
        labels: Mapping[str, str] | None = None,
        page_size: int | None = None,
    ) -> AsyncItems[Resolver]:
        """All resolvers that match, page by page."""
        return AsyncItems(
            lambda token: self.list(zone=zone, labels=labels, limit=page_size, page_token=token)
        )

    async def update(
        self,
        id: str,
        *,
        name: str | Omit | None = OMIT,
        labels: Mapping[str, str | None] | None = None,
    ) -> Resolver:
        """Changes the name, which None removes, and the given labels. None deletes a label."""
        body = UpdateResolverRequest(
            name=nullable(name), labels=optional(UpdateResolverRequestLabelsType0, labels)
        )
        return await self._http.call(
            update_resolver._get_kwargs(id, body=body), update_resolver._parse_response
        )

    async def replace(
        self,
        id: str,
        *,
        udp: ResolverAddress | Mapping[str, Any] | None = None,
        tcp: ResolverAddress | Mapping[str, Any] | None = None,
        tls: ResolverAddress | Mapping[str, Any] | None = None,
        https: ResolverHTTPS | Mapping[str, Any] | None = None,
        protocol: ResolverProtocol | str | None = None,
        idempotency_key: str | None = None,
    ) -> Resolver:
        """Replaces the settings."""
        body = ReplaceResolverRequest(
            protocol=protocol_of(protocol, udp=udp, tcp=tcp, tls=tls, https=https),
            udp=optional(ResolverAddress, udp),
            tcp=optional(ResolverAddress, tcp),
            tls=optional(ResolverAddress, tls),
            https=optional(ResolverHTTPS, https),
        )
        return await self._http.call(
            replace_resolver._get_kwargs(
                id, body=body, idempotency_key=request_key(idempotency_key)
            ),
            replace_resolver._parse_response,
        )

    async def delete(self, id: str) -> None:
        """Deletes a resolver that no workspace uses."""
        await self._http.call(delete_resolver._get_kwargs(id), delete_resolver._parse_response)
