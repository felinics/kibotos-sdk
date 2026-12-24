from http import HTTPStatus
from typing import Any

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.error_response import ErrorResponse
from ...models.guest_condition import GuestCondition
from ...models.workspace_page import WorkspacePage
from ...models.workspace_status import WorkspaceStatus
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    status: WorkspaceStatus | Unset = UNSET,
    guest_condition: GuestCondition | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> dict[str, Any]:

    params: dict[str, Any] = {}

    json_status: str | Unset = UNSET
    if not isinstance(status, Unset):
        json_status = status

    params["status"] = json_status

    json_guest_condition: str | Unset = UNSET
    if not isinstance(guest_condition, Unset):
        json_guest_condition = guest_condition

    params["guest_condition"] = json_guest_condition

    params["zone"] = zone

    params["limit"] = limit

    params["page_token"] = page_token

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "get",
        "url": "/v1/workspaces",
        "params": params,
    }

    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> ErrorResponse | WorkspacePage | None:
    if response.status_code == 200:
        response_200 = WorkspacePage.from_dict(response.json())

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
) -> Response[ErrorResponse | WorkspacePage]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient,
    status: WorkspaceStatus | Unset = UNSET,
    guest_condition: GuestCondition | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> Response[ErrorResponse | WorkspacePage]:
    """List workspaces

     List workspaces across zones permitted for the API key. Supports filtering by status,
    guest_condition, zone, and label.<key>=<value>. Requires workspaces:read.

    Args:
        status (WorkspaceStatus | Unset): Status of a workspace. `creating`, `starting`,
            `stopping`, `deleting`: the operation is in progress. `available`: it is running and can
            be used. `stopped`: files and volumes are kept, memory and processes are not. `failed`:
            creating or starting it failed; it can be started again or deleted. `unknown`: its status
            cannot be determined at the moment. Treat a value you do not know as not ready.
        guest_condition (GuestCondition | Unset): Whether the system inside a workspace answers
            health checks. `responding`: it does. `unresponsive`: it does not.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | WorkspacePage]
    """

    kwargs = _get_kwargs(
        status=status,
        guest_condition=guest_condition,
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
    status: WorkspaceStatus | Unset = UNSET,
    guest_condition: GuestCondition | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> ErrorResponse | WorkspacePage | None:
    """List workspaces

     List workspaces across zones permitted for the API key. Supports filtering by status,
    guest_condition, zone, and label.<key>=<value>. Requires workspaces:read.

    Args:
        status (WorkspaceStatus | Unset): Status of a workspace. `creating`, `starting`,
            `stopping`, `deleting`: the operation is in progress. `available`: it is running and can
            be used. `stopped`: files and volumes are kept, memory and processes are not. `failed`:
            creating or starting it failed; it can be started again or deleted. `unknown`: its status
            cannot be determined at the moment. Treat a value you do not know as not ready.
        guest_condition (GuestCondition | Unset): Whether the system inside a workspace answers
            health checks. `responding`: it does. `unresponsive`: it does not.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | WorkspacePage
    """

    return sync_detailed(
        client=client,
        status=status,
        guest_condition=guest_condition,
        zone=zone,
        limit=limit,
        page_token=page_token,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient,
    status: WorkspaceStatus | Unset = UNSET,
    guest_condition: GuestCondition | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> Response[ErrorResponse | WorkspacePage]:
    """List workspaces

     List workspaces across zones permitted for the API key. Supports filtering by status,
    guest_condition, zone, and label.<key>=<value>. Requires workspaces:read.

    Args:
        status (WorkspaceStatus | Unset): Status of a workspace. `creating`, `starting`,
            `stopping`, `deleting`: the operation is in progress. `available`: it is running and can
            be used. `stopped`: files and volumes are kept, memory and processes are not. `failed`:
            creating or starting it failed; it can be started again or deleted. `unknown`: its status
            cannot be determined at the moment. Treat a value you do not know as not ready.
        guest_condition (GuestCondition | Unset): Whether the system inside a workspace answers
            health checks. `responding`: it does. `unresponsive`: it does not.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | WorkspacePage]
    """

    kwargs = _get_kwargs(
        status=status,
        guest_condition=guest_condition,
        zone=zone,
        limit=limit,
        page_token=page_token,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    *,
    client: AuthenticatedClient,
    status: WorkspaceStatus | Unset = UNSET,
    guest_condition: GuestCondition | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> ErrorResponse | WorkspacePage | None:
    """List workspaces

     List workspaces across zones permitted for the API key. Supports filtering by status,
    guest_condition, zone, and label.<key>=<value>. Requires workspaces:read.

    Args:
        status (WorkspaceStatus | Unset): Status of a workspace. `creating`, `starting`,
            `stopping`, `deleting`: the operation is in progress. `available`: it is running and can
            be used. `stopped`: files and volumes are kept, memory and processes are not. `failed`:
            creating or starting it failed; it can be started again or deleted. `unknown`: its status
            cannot be determined at the moment. Treat a value you do not know as not ready.
        guest_condition (GuestCondition | Unset): Whether the system inside a workspace answers
            health checks. `responding`: it does. `unresponsive`: it does not.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | WorkspacePage
    """

    return (
        await asyncio_detailed(
            client=client,
            status=status,
            guest_condition=guest_condition,
            zone=zone,
            limit=limit,
            page_token=page_token,
        )
    ).parsed
