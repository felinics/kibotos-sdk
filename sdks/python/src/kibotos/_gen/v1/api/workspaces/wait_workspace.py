from http import HTTPStatus
from typing import Any
from urllib.parse import quote

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.error_response import ErrorResponse
from ...models.workspace import Workspace
from ...models.workspace_status import WorkspaceStatus
from ...types import UNSET, Response, Unset


def _get_kwargs(
    id: str,
    *,
    status: list[WorkspaceStatus],
    timeout: int | Unset = UNSET,
) -> dict[str, Any]:

    params: dict[str, Any] = {}

    json_status = []
    for status_item_data in status:
        status_item: str = status_item_data
        json_status.append(status_item)

    params["status"] = json_status

    params["timeout"] = timeout

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "get",
        "url": "/v1/workspaces/{id}/wait".format(
            id=quote(str(id), safe=""),
        ),
        "params": params,
    }

    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> ErrorResponse | Workspace | None:
    if response.status_code == 200:
        response_200 = Workspace.from_dict(response.json())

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

    if response.status_code == 408:
        response_408 = ErrorResponse.from_dict(response.json())

        return response_408

    if response.status_code == 409:
        response_409 = ErrorResponse.from_dict(response.json())

        return response_409

    if response.status_code == 503:
        response_503 = ErrorResponse.from_dict(response.json())

        return response_503

    if client.raise_on_unexpected_status:
        raise errors.UnexpectedStatus(response.status_code, response.content)
    else:
        return None


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> Response[ErrorResponse | Workspace]:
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
    status: list[WorkspaceStatus],
    timeout: int | Unset = UNSET,
) -> Response[ErrorResponse | Workspace]:
    """Wait for workspace status

     Block up to 60 seconds waiting for a workspace to enter one of the target statuses. A failed
    workspace answers 409 unexpected_status unless failed is one of them. A deleted workspace answers
    404. Requires workspaces:read.

    Args:
        id (str):
        status (list[WorkspaceStatus]):
        timeout (int | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | Workspace]
    """

    kwargs = _get_kwargs(
        id=id,
        status=status,
        timeout=timeout,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    id: str,
    *,
    client: AuthenticatedClient,
    status: list[WorkspaceStatus],
    timeout: int | Unset = UNSET,
) -> ErrorResponse | Workspace | None:
    """Wait for workspace status

     Block up to 60 seconds waiting for a workspace to enter one of the target statuses. A failed
    workspace answers 409 unexpected_status unless failed is one of them. A deleted workspace answers
    404. Requires workspaces:read.

    Args:
        id (str):
        status (list[WorkspaceStatus]):
        timeout (int | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | Workspace
    """

    return sync_detailed(
        id=id,
        client=client,
        status=status,
        timeout=timeout,
    ).parsed


async def asyncio_detailed(
    id: str,
    *,
    client: AuthenticatedClient,
    status: list[WorkspaceStatus],
    timeout: int | Unset = UNSET,
) -> Response[ErrorResponse | Workspace]:
    """Wait for workspace status

     Block up to 60 seconds waiting for a workspace to enter one of the target statuses. A failed
    workspace answers 409 unexpected_status unless failed is one of them. A deleted workspace answers
    404. Requires workspaces:read.

    Args:
        id (str):
        status (list[WorkspaceStatus]):
        timeout (int | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | Workspace]
    """

    kwargs = _get_kwargs(
        id=id,
        status=status,
        timeout=timeout,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    id: str,
    *,
    client: AuthenticatedClient,
    status: list[WorkspaceStatus],
    timeout: int | Unset = UNSET,
) -> ErrorResponse | Workspace | None:
    """Wait for workspace status

     Block up to 60 seconds waiting for a workspace to enter one of the target statuses. A failed
    workspace answers 409 unexpected_status unless failed is one of them. A deleted workspace answers
    404. Requires workspaces:read.

    Args:
        id (str):
        status (list[WorkspaceStatus]):
        timeout (int | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | Workspace
    """

    return (
        await asyncio_detailed(
            id=id,
            client=client,
            status=status,
            timeout=timeout,
        )
    ).parsed
