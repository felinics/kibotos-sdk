from http import HTTPStatus
from typing import Any
from urllib.parse import quote

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.error_response import ErrorResponse
from ...models.template_revision import TemplateRevision
from ...types import Response


def _get_kwargs(
    id: str,
    revision_id: str,
) -> dict[str, Any]:

    _kwargs: dict[str, Any] = {
        "method": "get",
        "url": "/v1/templates/{id}/revisions/{revision_id}".format(
            id=quote(str(id), safe=""),
            revision_id=quote(str(revision_id), safe=""),
        ),
    }

    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> ErrorResponse | TemplateRevision | None:
    if response.status_code == 200:
        response_200 = TemplateRevision.from_dict(response.json())

        return response_200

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
) -> Response[ErrorResponse | TemplateRevision]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    id: str,
    revision_id: str,
    *,
    client: AuthenticatedClient,
) -> Response[ErrorResponse | TemplateRevision]:
    """Get template revision

     Retrieve a specific revision of a template.
    Platform templates are public to authenticated callers. Organization templates require
    templates:read.

    Args:
        id (str):
        revision_id (str):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | TemplateRevision]
    """

    kwargs = _get_kwargs(
        id=id,
        revision_id=revision_id,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    id: str,
    revision_id: str,
    *,
    client: AuthenticatedClient,
) -> ErrorResponse | TemplateRevision | None:
    """Get template revision

     Retrieve a specific revision of a template.
    Platform templates are public to authenticated callers. Organization templates require
    templates:read.

    Args:
        id (str):
        revision_id (str):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | TemplateRevision
    """

    return sync_detailed(
        id=id,
        revision_id=revision_id,
        client=client,
    ).parsed


async def asyncio_detailed(
    id: str,
    revision_id: str,
    *,
    client: AuthenticatedClient,
) -> Response[ErrorResponse | TemplateRevision]:
    """Get template revision

     Retrieve a specific revision of a template.
    Platform templates are public to authenticated callers. Organization templates require
    templates:read.

    Args:
        id (str):
        revision_id (str):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | TemplateRevision]
    """

    kwargs = _get_kwargs(
        id=id,
        revision_id=revision_id,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    id: str,
    revision_id: str,
    *,
    client: AuthenticatedClient,
) -> ErrorResponse | TemplateRevision | None:
    """Get template revision

     Retrieve a specific revision of a template.
    Platform templates are public to authenticated callers. Organization templates require
    templates:read.

    Args:
        id (str):
        revision_id (str):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | TemplateRevision
    """

    return (
        await asyncio_detailed(
            id=id,
            revision_id=revision_id,
            client=client,
        )
    ).parsed
