from http import HTTPStatus
from typing import Any

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.build import Build
from ...models.create_build_request import CreateBuildRequest
from ...models.error_response import ErrorResponse
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    body: CreateBuildRequest,
    idempotency_key: str | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}
    if not isinstance(idempotency_key, Unset):
        headers["Idempotency-Key"] = idempotency_key

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v1/builds",
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> Build | ErrorResponse | None:
    if response.status_code == 202:
        response_202 = Build.from_dict(response.json())

        return response_202

    if response.status_code == 400:
        response_400 = ErrorResponse.from_dict(response.json())

        return response_400

    if response.status_code == 401:
        response_401 = ErrorResponse.from_dict(response.json())

        return response_401

    if response.status_code == 403:
        response_403 = ErrorResponse.from_dict(response.json())

        return response_403

    if response.status_code == 404:
        response_404 = ErrorResponse.from_dict(response.json())

        return response_404

    if response.status_code == 409:
        response_409 = ErrorResponse.from_dict(response.json())

        return response_409

    if response.status_code == 501:
        response_501 = ErrorResponse.from_dict(response.json())

        return response_501

    if response.status_code == 503:
        response_503 = ErrorResponse.from_dict(response.json())

        return response_503

    if client.raise_on_unexpected_status:
        raise errors.UnexpectedStatus(response.status_code, response.content)
    else:
        return None


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> Response[Build | ErrorResponse]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient,
    body: CreateBuildRequest,
    idempotency_key: str | Unset = UNSET,
) -> Response[Build | ErrorResponse]:
    """Create a build

     Build a template or Pack in a workspace of your organization, publish it and register it. With an
    archive as the source, wait for awaiting_source, request an upload, send the archive and start the
    build. With an image as the source, the build starts by itself. The workspace counts against the
    quota of the organization and is deleted when the build ends. While the zone has no room for it, the
    build waits in preparing for up to 5 minutes. Requires templates:write for a template and
    packs:write for a Pack.

    Args:
        idempotency_key (str | Unset):
        body (CreateBuildRequest): What to build and where the content comes from.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Build | ErrorResponse]
    """

    kwargs = _get_kwargs(
        body=body,
        idempotency_key=idempotency_key,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    *,
    client: AuthenticatedClient,
    body: CreateBuildRequest,
    idempotency_key: str | Unset = UNSET,
) -> Build | ErrorResponse | None:
    """Create a build

     Build a template or Pack in a workspace of your organization, publish it and register it. With an
    archive as the source, wait for awaiting_source, request an upload, send the archive and start the
    build. With an image as the source, the build starts by itself. The workspace counts against the
    quota of the organization and is deleted when the build ends. While the zone has no room for it, the
    build waits in preparing for up to 5 minutes. Requires templates:write for a template and
    packs:write for a Pack.

    Args:
        idempotency_key (str | Unset):
        body (CreateBuildRequest): What to build and where the content comes from.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Build | ErrorResponse
    """

    return sync_detailed(
        client=client,
        body=body,
        idempotency_key=idempotency_key,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient,
    body: CreateBuildRequest,
    idempotency_key: str | Unset = UNSET,
) -> Response[Build | ErrorResponse]:
    """Create a build

     Build a template or Pack in a workspace of your organization, publish it and register it. With an
    archive as the source, wait for awaiting_source, request an upload, send the archive and start the
    build. With an image as the source, the build starts by itself. The workspace counts against the
    quota of the organization and is deleted when the build ends. While the zone has no room for it, the
    build waits in preparing for up to 5 minutes. Requires templates:write for a template and
    packs:write for a Pack.

    Args:
        idempotency_key (str | Unset):
        body (CreateBuildRequest): What to build and where the content comes from.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Build | ErrorResponse]
    """

    kwargs = _get_kwargs(
        body=body,
        idempotency_key=idempotency_key,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    *,
    client: AuthenticatedClient,
    body: CreateBuildRequest,
    idempotency_key: str | Unset = UNSET,
) -> Build | ErrorResponse | None:
    """Create a build

     Build a template or Pack in a workspace of your organization, publish it and register it. With an
    archive as the source, wait for awaiting_source, request an upload, send the archive and start the
    build. With an image as the source, the build starts by itself. The workspace counts against the
    quota of the organization and is deleted when the build ends. While the zone has no room for it, the
    build waits in preparing for up to 5 minutes. Requires templates:write for a template and
    packs:write for a Pack.

    Args:
        idempotency_key (str | Unset):
        body (CreateBuildRequest): What to build and where the content comes from.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Build | ErrorResponse
    """

    return (
        await asyncio_detailed(
            client=client,
            body=body,
            idempotency_key=idempotency_key,
        )
    ).parsed
