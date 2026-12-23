from http import HTTPStatus
from typing import Any

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.create_registry_credential_request import CreateRegistryCredentialRequest
from ...models.error_response import ErrorResponse
from ...models.registry_credential import RegistryCredential
from ...types import Response


def _get_kwargs(
    *,
    body: CreateRegistryCredentialRequest,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v1/registry/credentials",
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> ErrorResponse | RegistryCredential | None:
    if response.status_code == 201:
        response_201 = RegistryCredential.from_dict(response.json())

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
) -> Response[ErrorResponse | RegistryCredential]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient,
    body: CreateRegistryCredentialRequest,
) -> Response[ErrorResponse | RegistryCredential]:
    """Issue a registry push credential

     The credential permits pushes only to the named repository under the tenant prefix, not its
    descendants. The password is returned once. Requires templates:write.

    Args:
        body (CreateRegistryCredentialRequest): Selects the repository to push to.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | RegistryCredential]
    """

    kwargs = _get_kwargs(
        body=body,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    *,
    client: AuthenticatedClient,
    body: CreateRegistryCredentialRequest,
) -> ErrorResponse | RegistryCredential | None:
    """Issue a registry push credential

     The credential permits pushes only to the named repository under the tenant prefix, not its
    descendants. The password is returned once. Requires templates:write.

    Args:
        body (CreateRegistryCredentialRequest): Selects the repository to push to.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | RegistryCredential
    """

    return sync_detailed(
        client=client,
        body=body,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient,
    body: CreateRegistryCredentialRequest,
) -> Response[ErrorResponse | RegistryCredential]:
    """Issue a registry push credential

     The credential permits pushes only to the named repository under the tenant prefix, not its
    descendants. The password is returned once. Requires templates:write.

    Args:
        body (CreateRegistryCredentialRequest): Selects the repository to push to.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | RegistryCredential]
    """

    kwargs = _get_kwargs(
        body=body,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    *,
    client: AuthenticatedClient,
    body: CreateRegistryCredentialRequest,
) -> ErrorResponse | RegistryCredential | None:
    """Issue a registry push credential

     The credential permits pushes only to the named repository under the tenant prefix, not its
    descendants. The password is returned once. Requires templates:write.

    Args:
        body (CreateRegistryCredentialRequest): Selects the repository to push to.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | RegistryCredential
    """

    return (
        await asyncio_detailed(
            client=client,
            body=body,
        )
    ).parsed
