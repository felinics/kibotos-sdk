from http import HTTPStatus
from typing import Any
from urllib.parse import quote

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.create_exposure_request import CreateExposureRequest
from ...models.error_response import ErrorResponse
from ...models.exposure import Exposure
from ...types import UNSET, Response, Unset


def _get_kwargs(
    id: str,
    *,
    body: CreateExposureRequest,
    idempotency_key: str | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}
    if not isinstance(idempotency_key, Unset):
        headers["Idempotency-Key"] = idempotency_key

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v1/workspaces/{id}/exposures".format(
            id=quote(str(id), safe=""),
        ),
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> ErrorResponse | Exposure | None:
    if response.status_code == 201:
        response_201 = Exposure.from_dict(response.json())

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
) -> Response[ErrorResponse | Exposure]:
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
    body: CreateExposureRequest,
    idempotency_key: str | Unset = UNSET,
) -> Response[ErrorResponse | Exposure]:
    """Create workspace exposure

     Create a public HTTPS URL forwarding to a TCP port inside an available workspace. Requires
    exposures:write.

    Args:
        id (str):
        idempotency_key (str | Unset):
        body (CreateExposureRequest): Describes the port to expose.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | Exposure]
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
    body: CreateExposureRequest,
    idempotency_key: str | Unset = UNSET,
) -> ErrorResponse | Exposure | None:
    """Create workspace exposure

     Create a public HTTPS URL forwarding to a TCP port inside an available workspace. Requires
    exposures:write.

    Args:
        id (str):
        idempotency_key (str | Unset):
        body (CreateExposureRequest): Describes the port to expose.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | Exposure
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
    body: CreateExposureRequest,
    idempotency_key: str | Unset = UNSET,
) -> Response[ErrorResponse | Exposure]:
    """Create workspace exposure

     Create a public HTTPS URL forwarding to a TCP port inside an available workspace. Requires
    exposures:write.

    Args:
        id (str):
        idempotency_key (str | Unset):
        body (CreateExposureRequest): Describes the port to expose.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | Exposure]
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
    body: CreateExposureRequest,
    idempotency_key: str | Unset = UNSET,
) -> ErrorResponse | Exposure | None:
    """Create workspace exposure

     Create a public HTTPS URL forwarding to a TCP port inside an available workspace. Requires
    exposures:write.

    Args:
        id (str):
        idempotency_key (str | Unset):
        body (CreateExposureRequest): Describes the port to expose.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | Exposure
    """

    return (
        await asyncio_detailed(
            id=id,
            client=client,
            body=body,
            idempotency_key=idempotency_key,
        )
    ).parsed
