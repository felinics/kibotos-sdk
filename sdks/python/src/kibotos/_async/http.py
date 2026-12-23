"""Requests: authentication, retries, time limits and errors."""

from __future__ import annotations

from collections.abc import AsyncIterable, Callable, Mapping
from typing import Any, Final, TypeVar

import httpx2

from .._config import USER_AGENT, Config
from .._failures import api_error, connection_error, invalid_response
from .._gen.v1.client import Client as GeneratedClient
from .._gen.v1.errors import UnexpectedStatus
from .._gen.v1.models.error_response import ErrorResponse
from .._retry import Retries
from ..errors import APIConnectionError, APIError
from ._io import sleep

T = TypeVar("T")

# The generated functions ask it one thing: whether an undocumented status is an error.
_GENERATED: Final = GeneratedClient(base_url="", raise_on_unexpected_status=True)


class AsyncHTTP:
    """Sends requests to the v1 API and to workspaces."""

    def __init__(
        self,
        config: Config,
        client: httpx2.AsyncClient | None = None,
        transport: httpx2.AsyncBaseTransport | None = None,
    ) -> None:
        self.config = config
        self._owned = client is None
        # A stream of a workspace holds a connection for as long as it lasts, so there is no limit.
        self._client = client or httpx2.AsyncClient(
            transport=transport,
            limits=httpx2.Limits(max_connections=None, max_keepalive_connections=20),
        )

    async def close(self) -> None:
        if self._owned:
            await self._client.aclose()

    async def call(
        self,
        request: dict[str, Any],
        parse: Callable[..., T | ErrorResponse | None],
        *,
        timeout: float | None = None,
    ) -> T:
        """Calls an operation of the v1 API.

        ``request`` and ``parse`` are what the generated ``_get_kwargs`` returned and the generated
        ``_parse_response`` of the same operation.
        """
        retries = Retries(self.config)
        while True:
            try:
                return await self.once(request, parse, timeout=timeout)
            except (APIError, APIConnectionError) as error:
                delay = retries.delay(error)
                if delay is None:
                    raise
            await sleep(delay)

    async def once(
        self,
        request: dict[str, Any],
        parse: Callable[..., T | ErrorResponse | None],
        *,
        timeout: float | None = None,
    ) -> T:
        """Like ``call``, without retries."""
        if {"", ".", ".."} & set(request["url"].split("/")[1:]):
            raise ValueError("an ID must not be empty")
        limit = timeout if timeout is not None else self.config.timeout
        response = await self.open(
            request["method"],
            self.config.root + request["url"],
            credential=self.config.api_key,
            headers={
                "Accept": "application/json",
                **self.config.headers,
                **request.get("headers", {}),
            },
            params=request.get("params"),
            json=request.get("json"),
            timeout=limit,
        )
        body = await self.read(response, limit)
        if not response.is_success:
            raise api_error(response.status_code, response.headers, body)
        try:
            result = parse(client=_GENERATED, response=response)
        except UnexpectedStatus:
            problem = f"status {response.status_code}"
        except (AttributeError, KeyError, TypeError, ValueError) as error:
            problem = f"{type(error).__name__}: {error}"
        else:
            return result  # type: ignore[return-value]
        raise invalid_response(response.status_code, response.headers, problem)

    async def open(
        self,
        method: str,
        url: str,
        *,
        credential: str,
        headers: Mapping[str, str] | None = None,
        params: Mapping[str, Any] | None = None,
        json: Any = None,
        content: bytes | AsyncIterable[bytes] | None = None,
        timeout: float | None = None,
        read_timeout: float | None = None,
    ) -> httpx2.Response:
        """Sends one request and returns the response before its body, which the caller reads and closes."""
        limit = timeout if timeout is not None else self.config.timeout
        request = self._client.build_request(
            method,
            url,
            headers={
                "User-Agent": USER_AGENT,
                **(headers or {}),
                "Authorization": f"Bearer {credential}",
            },
            params=params,
            json=json,
            content=content,
            timeout=httpx2.Timeout(limit, read=read_timeout or limit),
        )
        try:
            # A redirect would hand the credential to another server.
            return await self._client.send(request, stream=True, auth=None, follow_redirects=False)
        except httpx2.RequestError as error:
            reading = isinstance(error, httpx2.ReadTimeout)
            raise connection_error(error, (reading and read_timeout) or limit) from error

    async def read(
        self, response: httpx2.Response, timeout: float | None = None, limit: int | None = None
    ) -> bytes:
        """Reads a body to its end and closes the response."""
        try:
            if limit is None:
                return await response.aread()
            body = bytearray()
            async for chunk in response.aiter_bytes():
                body += chunk
                if len(body) > limit:
                    raise invalid_response(
                        response.status_code, response.headers, f"more than {limit} bytes"
                    )
            return bytes(body)
        except httpx2.RequestError as error:
            raise connection_error(error, timeout) from error
        finally:
            await response.aclose()
