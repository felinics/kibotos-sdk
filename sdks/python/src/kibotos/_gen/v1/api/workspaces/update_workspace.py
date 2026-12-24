from http import HTTPStatus
from typing import Any
from urllib.parse import quote

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.error_response import ErrorResponse
from ...models.update_workspace_request import UpdateWorkspaceRequest
from ...models.workspace import Workspace
from ...types import Response


def _get_kwargs(
    id: str,
    *,
    body: UpdateWorkspaceRequest,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    _kwargs: dict[str, Any] = {
        "method": "patch",
        "url": "/v1/workspaces/{id}".format(
            id=quote(str(id), safe=""),
        ),
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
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

    if response.status_code == 409:
        response_409 = ErrorResponse.from_dict(response.json())

        return response_409

    if response.status_code == 503:
        response_503 = ErrorResponse.from_dict(response.json())

        return response_503

    if response.status_code == 507:
        response_507 = ErrorResponse.from_dict(response.json())

        return response_507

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
    body: UpdateWorkspaceRequest,
) -> Response[ErrorResponse | Workspace]:
    """Update workspace

     Update a workspace's display name and merge-patch labels. Stopped or failed workspaces can also
    change CPU and memory or grow the root disk. CPU, memory, root disk, name and labels are changed one
    after another, in this order. If one of them fails, the changes before it stay. Requires
    workspaces:write.

    Args:
        id (str):
        body (UpdateWorkspaceRequest): Fields to change. Fields you omit keep their value.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | Workspace]
    """

    kwargs = _get_kwargs(
        id=id,
        body=body,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    id: str,
    *,
    client: AuthenticatedClient,
    body: UpdateWorkspaceRequest,
) -> ErrorResponse | Workspace | None:
    """Update workspace

     Update a workspace's display name and merge-patch labels. Stopped or failed workspaces can also
    change CPU and memory or grow the root disk. CPU, memory, root disk, name and labels are changed one
    after another, in this order. If one of them fails, the changes before it stay. Requires
    workspaces:write.

    Args:
        id (str):
        body (UpdateWorkspaceRequest): Fields to change. Fields you omit keep their value.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | Workspace
    """

    return sync_detailed(
        id=id,
        client=client,
        body=body,
    ).parsed


async def asyncio_detailed(
    id: str,
    *,
    client: AuthenticatedClient,
    body: UpdateWorkspaceRequest,
) -> Response[ErrorResponse | Workspace]:
    """Update workspace

     Update a workspace's display name and merge-patch labels. Stopped or failed workspaces can also
    change CPU and memory or grow the root disk. CPU, memory, root disk, name and labels are changed one
    after another, in this order. If one of them fails, the changes before it stay. Requires
    workspaces:write.

    Args:
        id (str):
        body (UpdateWorkspaceRequest): Fields to change. Fields you omit keep their value.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | Workspace]
    """

    kwargs = _get_kwargs(
        id=id,
        body=body,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    id: str,
    *,
    client: AuthenticatedClient,
    body: UpdateWorkspaceRequest,
) -> ErrorResponse | Workspace | None:
    """Update workspace

     Update a workspace's display name and merge-patch labels. Stopped or failed workspaces can also
    change CPU and memory or grow the root disk. CPU, memory, root disk, name and labels are changed one
    after another, in this order. If one of them fails, the changes before it stay. Requires
    workspaces:write.

    Args:
        id (str):
        body (UpdateWorkspaceRequest): Fields to change. Fields you omit keep their value.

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
            body=body,
        )
    ).parsed
