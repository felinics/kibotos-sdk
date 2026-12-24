"""The client."""

from __future__ import annotations

from collections.abc import Mapping
from types import TracebackType
from typing import ParamSpec, Self, TypeVar

import httpx2

from .._config import (
    DEFAULT_INITIAL_BACKOFF,
    DEFAULT_MAX_BACKOFF,
    DEFAULT_MAX_RETRIES,
    DEFAULT_TIMEOUT,
    make_config,
)
from .._convert import Operation, operation_request
from .http import AsyncHTTP
from .resources.builds import AsyncBuilds
from .resources.egresses import AsyncEgresses
from .resources.exposures import AsyncExposures
from .resources.packs import AsyncPacks
from .resources.registry import AsyncRegistry
from .resources.resolvers import AsyncResolvers
from .resources.templates import AsyncTemplates
from .resources.volumes import AsyncVolumes
from .resources.workspaces import AsyncWorkspaces
from .resources.zones import AsyncZones

P = ParamSpec("P")
T = TypeVar("T")


class AsyncKibotos:
    """A client of the Kibotos API for asyncio.

    Use it with ``async with``, or call ``close()`` at the end.

    Args:
        api_key: Defaults to the environment variable ``KIBOTOS_API_KEY``.
        base_url: Defaults to ``KIBOTOS_API_URL``, then to ``https://api.kibo.to/v1``. The ``/v1``
            may be missing.
        organization: Only needed with a token that belongs to a person instead of an organization.
        timeout: The time limit for a request in seconds. Every attempt has its own.
        max_retries: How often a failed request is repeated where that can help.
        headers: Sent with every request to the API, but not to workspaces.
        http_client: Used instead of an own ``httpx2.AsyncClient``, and not closed.
        transport: The transport of the own ``httpx2.AsyncClient``.
        initial_backoff: The pause before the first retry in seconds. It doubles every time.
        max_backoff: The longest pause.
    """

    def __init__(
        self,
        *,
        api_key: str | None = None,
        base_url: str | None = None,
        organization: str | None = None,
        timeout: float = DEFAULT_TIMEOUT,
        max_retries: int = DEFAULT_MAX_RETRIES,
        headers: Mapping[str, str] | None = None,
        http_client: httpx2.AsyncClient | None = None,
        transport: httpx2.AsyncBaseTransport | None = None,
        initial_backoff: float = DEFAULT_INITIAL_BACKOFF,
        max_backoff: float = DEFAULT_MAX_BACKOFF,
    ) -> None:
        config = make_config(
            api_key=api_key,
            base_url=base_url,
            organization=organization,
            headers=headers,
            timeout=timeout,
            max_retries=max_retries,
            initial_backoff=initial_backoff,
            max_backoff=max_backoff,
        )
        self._http = AsyncHTTP(config, http_client, transport)
        self.workspaces = AsyncWorkspaces(self._http)
        self.volumes = AsyncVolumes(self._http)
        self.exposures = AsyncExposures(self._http)
        self.egresses = AsyncEgresses(self._http)
        self.resolvers = AsyncResolvers(self._http)
        self.builds = AsyncBuilds(self._http)
        self.templates = AsyncTemplates(self._http, self.builds)
        self.packs = AsyncPacks(self._http, self.builds)
        self.registry = AsyncRegistry(self._http)
        self.zones = AsyncZones(self._http)

    def __repr__(self) -> str:
        return f"<{type(self).__name__} base_url={self.base_url!r}>"

    @property
    def base_url(self) -> str:
        return self._http.config.base_url

    async def call(self, operation: Operation[P, T], *args: P.args, **kwargs: P.kwargs) -> T:
        """Calls an operation of ``kibotos.api``, for which the SDK has no method yet.

        The settings of the client, retries and errors are those of all other methods.
        """
        request = operation_request(operation._get_kwargs, *args, **kwargs)
        return await self._http.call(request, operation._parse_response)

    async def close(self) -> None:
        """Closes the connections."""
        await self._http.close()

    async def __aenter__(self) -> Self:
        return self

    async def __aexit__(
        self,
        kind: type[BaseException] | None,
        error: BaseException | None,
        traceback: TracebackType | None,
    ) -> None:
        await self.close()
