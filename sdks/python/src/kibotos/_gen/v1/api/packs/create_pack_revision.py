from http import HTTPStatus
from typing import Any
from urllib.parse import quote

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.create_pack_revision_request import CreatePackRevisionRequest
from ...models.error_response import ErrorResponse
from ...models.pack_revision import PackRevision
from ...types import UNSET, Response, Unset


def _get_kwargs(
    id: str,
    *,
    body: CreatePackRevisionRequest,
    idempotency_key: str | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}
    if not isinstance(idempotency_key, Unset):
        headers["Idempotency-Key"] = idempotency_key

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v1/packs/{id}/revisions".format(
            id=quote(str(id), safe=""),
        ),
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> ErrorResponse | PackRevision | None:
    if response.status_code == 201:
        response_201 = PackRevision.from_dict(response.json())

        return response_201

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
) -> Response[ErrorResponse | PackRevision]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    id: str,
    *,
    client: AuthenticatedClient,
    body: CreatePackRevisionRequest,
    idempotency_key: str | Unset = UNSET,
) -> Response[ErrorResponse | PackRevision]:
    """Register a Pack revision

     Publish another image of an organization Pack in the same zone. Requires packs:write.

    Args:
        id (str):
        idempotency_key (str | Unset):
        body (CreatePackRevisionRequest): Describes a new revision of a Pack. Push the image
            first.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | PackRevision]
    """

    kwargs = _get_kwargs(
        id=id,
        body=body,
        idempotency_key=idempotency_key,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    id: str,
    *,
    client: AuthenticatedClient,
    body: CreatePackRevisionRequest,
    idempotency_key: str | Unset = UNSET,
) -> ErrorResponse | PackRevision | None:
    """Register a Pack revision

     Publish another image of an organization Pack in the same zone. Requires packs:write.

    Args:
        id (str):
        idempotency_key (str | Unset):
        body (CreatePackRevisionRequest): Describes a new revision of a Pack. Push the image
            first.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | PackRevision
    """

    return sync_detailed(
        id=id,
        client=client,
        body=body,
        idempotency_key=idempotency_key,
    ).parsed


async def asyncio_detailed(
    id: str,
    *,
    client: AuthenticatedClient,
    body: CreatePackRevisionRequest,
    idempotency_key: str | Unset = UNSET,
) -> Response[ErrorResponse | PackRevision]:
    """Register a Pack revision

     Publish another image of an organization Pack in the same zone. Requires packs:write.

    Args:
        id (str):
        idempotency_key (str | Unset):
        body (CreatePackRevisionRequest): Describes a new revision of a Pack. Push the image
            first.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | PackRevision]
    """

    kwargs = _get_kwargs(
        id=id,
        body=body,
        idempotency_key=idempotency_key,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    id: str,
    *,
    client: AuthenticatedClient,
    body: CreatePackRevisionRequest,
    idempotency_key: str | Unset = UNSET,
) -> ErrorResponse | PackRevision | None:
    """Register a Pack revision

     Publish another image of an organization Pack in the same zone. Requires packs:write.

    Args:
        id (str):
        idempotency_key (str | Unset):
        body (CreatePackRevisionRequest): Describes a new revision of a Pack. Push the image
            first.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | PackRevision
    """

    return (
        await asyncio_detailed(
            id=id,
            client=client,
            body=body,
            idempotency_key=idempotency_key,
        )
    ).parsed
