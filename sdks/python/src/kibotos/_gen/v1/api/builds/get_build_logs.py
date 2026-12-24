from http import HTTPStatus
from typing import Any
from urllib.parse import quote

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.build_logs import BuildLogs
from ...models.error_response import ErrorResponse
from ...types import UNSET, Response, Unset


def _get_kwargs(
    id: str,
    *,
    offset: int | Unset = UNSET,
    timeout: int | Unset = UNSET,
) -> dict[str, Any]:

    params: dict[str, Any] = {}

    params["offset"] = offset

    params["timeout"] = timeout

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "get",
        "url": "/v1/builds/{id}/logs".format(
            id=quote(str(id), safe=""),
        ),
        "params": params,
    }

    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> BuildLogs | ErrorResponse | None:
    if response.status_code == 200:
        response_200 = BuildLogs.from_dict(response.json())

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
) -> Response[BuildLogs | ErrorResponse]:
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
    offset: int | Unset = UNSET,
    timeout: int | Unset = UNSET,
) -> Response[BuildLogs | ErrorResponse]:
    """Read the log of a build

     Returns the log from offset on, at most 256 KiB at once. To follow a build, pass next_offset as the
    next offset and a timeout, until complete is true. The whole log can be read while the build runs,
    and its last 100 KiB after that. It has the output of the build; why the check or push of the image
    failed is in failure. Requires templates:read for a template and packs:read for a Pack.

    Args:
        id (str):
        offset (int | Unset):
        timeout (int | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[BuildLogs | ErrorResponse]
    """

    kwargs = _get_kwargs(
        id=id,
        offset=offset,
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
    offset: int | Unset = UNSET,
    timeout: int | Unset = UNSET,
) -> BuildLogs | ErrorResponse | None:
    """Read the log of a build

     Returns the log from offset on, at most 256 KiB at once. To follow a build, pass next_offset as the
    next offset and a timeout, until complete is true. The whole log can be read while the build runs,
    and its last 100 KiB after that. It has the output of the build; why the check or push of the image
    failed is in failure. Requires templates:read for a template and packs:read for a Pack.

    Args:
        id (str):
        offset (int | Unset):
        timeout (int | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        BuildLogs | ErrorResponse
    """

    return sync_detailed(
        id=id,
        client=client,
        offset=offset,
        timeout=timeout,
    ).parsed


async def asyncio_detailed(
    id: str,
    *,
    client: AuthenticatedClient,
    offset: int | Unset = UNSET,
    timeout: int | Unset = UNSET,
) -> Response[BuildLogs | ErrorResponse]:
    """Read the log of a build

     Returns the log from offset on, at most 256 KiB at once. To follow a build, pass next_offset as the
    next offset and a timeout, until complete is true. The whole log can be read while the build runs,
    and its last 100 KiB after that. It has the output of the build; why the check or push of the image
    failed is in failure. Requires templates:read for a template and packs:read for a Pack.

    Args:
        id (str):
        offset (int | Unset):
        timeout (int | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[BuildLogs | ErrorResponse]
    """

    kwargs = _get_kwargs(
        id=id,
        offset=offset,
        timeout=timeout,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    id: str,
    *,
    client: AuthenticatedClient,
    offset: int | Unset = UNSET,
    timeout: int | Unset = UNSET,
) -> BuildLogs | ErrorResponse | None:
    """Read the log of a build

     Returns the log from offset on, at most 256 KiB at once. To follow a build, pass next_offset as the
    next offset and a timeout, until complete is true. The whole log can be read while the build runs,
    and its last 100 KiB after that. It has the output of the build; why the check or push of the image
    failed is in failure. Requires templates:read for a template and packs:read for a Pack.

    Args:
        id (str):
        offset (int | Unset):
        timeout (int | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        BuildLogs | ErrorResponse
    """

    return (
        await asyncio_detailed(
            id=id,
            client=client,
            offset=offset,
            timeout=timeout,
        )
    ).parsed
