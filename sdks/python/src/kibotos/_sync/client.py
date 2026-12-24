# Written by scripts/sync.py from _async/client.py. DO NOT EDIT.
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
from .http import HTTP
from .resources.builds import Builds
from .resources.egresses import Egresses
from .resources.exposures import Exposures
from .resources.packs import Packs
from .resources.registry import Registry
from .resources.resolvers import Resolvers
from .resources.templates import Templates
from .resources.volumes import Volumes
from .resources.workspaces import Workspaces
from .resources.zones import Zones

P = ParamSpec("P")
T = TypeVar("T")


class Kibotos:
    """A client of the Kibotos API.

    Use it with ``with``, or call ``close()`` at the end.

    Args:
        api_key: Defaults to the environment variable ``KIBOTOS_API_KEY``.
        base_url: Defaults to ``KIBOTOS_API_URL``, then to ``https://api.kibo.to/v1``. The ``/v1``
            may be missing.
        organization: Only needed with a token that belongs to a person instead of an organization.
        timeout: The time limit for a request in seconds. Every attempt has its own.
        max_retries: How often a failed request is repeated where that can help.
        headers: Sent with every request to the API, but not to workspaces.
        http_client: Used instead of an own ``httpx2.Client``, and not closed.
        transport: The transport of the own ``httpx2.Client``.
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
        http_client: httpx2.Client | None = None,
        transport: httpx2.BaseTransport | None = None,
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
        self._http = HTTP(config, http_client, transport)
        self.workspaces = Workspaces(self._http)
        self.volumes = Volumes(self._http)
        self.exposures = Exposures(self._http)
        self.egresses = Egresses(self._http)
        self.resolvers = Resolvers(self._http)
        self.builds = Builds(self._http)
        self.templates = Templates(self._http, self.builds)
        self.packs = Packs(self._http, self.builds)
        self.registry = Registry(self._http)
        self.zones = Zones(self._http)

    def __repr__(self) -> str:
        return f"<{type(self).__name__} base_url={self.base_url!r}>"

    @property
    def base_url(self) -> str:
        return self._http.config.base_url

    def call(self, operation: Operation[P, T], *args: P.args, **kwargs: P.kwargs) -> T:
        """Calls an operation of ``kibotos.api``, for which the SDK has no method yet.

        The settings of the client, retries and errors are those of all other methods.
        """
        request = operation_request(operation._get_kwargs, *args, **kwargs)
        return self._http.call(request, operation._parse_response)

    def close(self) -> None:
        """Closes the connections."""
        self._http.close()

    def __enter__(self) -> Self:
        return self

    def __exit__(
        self,
        kind: type[BaseException] | None,
        error: BaseException | None,
        traceback: TracebackType | None,
    ) -> None:
        self.close()
