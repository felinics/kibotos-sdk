from http import HTTPStatus
from typing import Any

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.catalog_owner import CatalogOwner
from ...models.error_response import ErrorResponse
from ...models.template_page import TemplatePage
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    owner: CatalogOwner | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> dict[str, Any]:

    params: dict[str, Any] = {}

    json_owner: str | Unset = UNSET
    if not isinstance(owner, Unset):
        json_owner = owner

    params["owner"] = json_owner

    params["zone"] = zone

    params["limit"] = limit

    params["page_token"] = page_token

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "get",
        "url": "/v1/templates",
        "params": params,
    }

    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> ErrorResponse | TemplatePage | None:
    if response.status_code == 200:
        response_200 = TemplatePage.from_dict(response.json())

        return response_200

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

    if response.status_code == 503:
        response_503 = ErrorResponse.from_dict(response.json())

        return response_503

    if client.raise_on_unexpected_status:
        raise errors.UnexpectedStatus(response.status_code, response.content)
    else:
        return None


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> Response[ErrorResponse | TemplatePage]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient,
    owner: CatalogOwner | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> Response[ErrorResponse | TemplatePage]:
    """List templates

     List available templates across zones permitted for the API key.
    Platform templates are public to authenticated callers. Organization templates require
    templates:read.

    Args:
        owner (CatalogOwner | Unset): Who publishes a template or Pack. `platform`: Kibotos, for
            every organization. `organization`: your organization, for itself only.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | TemplatePage]
    """

    kwargs = _get_kwargs(
        owner=owner,
        zone=zone,
        limit=limit,
        page_token=page_token,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    *,
    client: AuthenticatedClient,
    owner: CatalogOwner | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> ErrorResponse | TemplatePage | None:
    """List templates

     List available templates across zones permitted for the API key.
    Platform templates are public to authenticated callers. Organization templates require
    templates:read.

    Args:
        owner (CatalogOwner | Unset): Who publishes a template or Pack. `platform`: Kibotos, for
            every organization. `organization`: your organization, for itself only.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | TemplatePage
    """

    return sync_detailed(
        client=client,
        owner=owner,
        zone=zone,
        limit=limit,
        page_token=page_token,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient,
    owner: CatalogOwner | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> Response[ErrorResponse | TemplatePage]:
    """List templates

     List available templates across zones permitted for the API key.
    Platform templates are public to authenticated callers. Organization templates require
    templates:read.

    Args:
        owner (CatalogOwner | Unset): Who publishes a template or Pack. `platform`: Kibotos, for
            every organization. `organization`: your organization, for itself only.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | TemplatePage]
    """

    kwargs = _get_kwargs(
        owner=owner,
        zone=zone,
        limit=limit,
        page_token=page_token,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    *,
    client: AuthenticatedClient,
    owner: CatalogOwner | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> ErrorResponse | TemplatePage | None:
    """List templates

     List available templates across zones permitted for the API key.
    Platform templates are public to authenticated callers. Organization templates require
    templates:read.

    Args:
        owner (CatalogOwner | Unset): Who publishes a template or Pack. `platform`: Kibotos, for
            every organization. `organization`: your organization, for itself only.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | TemplatePage
    """

    return (
        await asyncio_detailed(
            client=client,
            owner=owner,
            zone=zone,
            limit=limit,
            page_token=page_token,
        )
    ).parsed
