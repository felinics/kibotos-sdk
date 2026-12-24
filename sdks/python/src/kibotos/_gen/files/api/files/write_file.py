from http import HTTPStatus
from typing import Any

import httpx2

from ...client import AuthenticatedClient, Client
from ...models.error_body import ErrorBody
from ...models.put_result import PutResult
from ...models.write_file_create_only import (
    WriteFileCreateOnly,
)
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    body: str | Unset = UNSET,
    mode: str | Unset = "0600",
    create_only: WriteFileCreateOnly | Unset = UNSET,
    path: str,
    user: str | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    params: dict[str, Any] = {}

    params["mode"] = mode

    json_create_only: str | Unset = UNSET
    if not isinstance(create_only, Unset):
        json_create_only = create_only

    params["create_only"] = json_create_only

    params["path"] = path

    params["user"] = user

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "put",
        "url": "/v1/files",
        "params": params,
    }

    if not isinstance(body, Unset):
        _kwargs["content"] = body.payload
    headers["Content-Type"] = "*/*"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> ErrorBody | PutResult:
    if response.status_code == 200:
        response_200 = PutResult.from_dict(response.json())

        return response_200

    if response.status_code == 400:
        response_400 = ErrorBody.from_dict(response.json())

        return response_400

    if response.status_code == 401:
        response_401 = ErrorBody.from_dict(response.json())

        return response_401

    if response.status_code == 403:
        response_403 = ErrorBody.from_dict(response.json())

        return response_403

    if response.status_code == 409:
        response_409 = ErrorBody.from_dict(response.json())

        return response_409

    if response.status_code == 413:
        response_413 = ErrorBody.from_dict(response.json())

        return response_413

    if response.status_code == 429:
        response_429 = ErrorBody.from_dict(response.json())

        return response_429

    if response.status_code == 500:
        response_500 = ErrorBody.from_dict(response.json())

        return response_500

    if response.status_code == 503:
        response_503 = ErrorBody.from_dict(response.json())

        return response_503

    response_default = ErrorBody.from_dict(response.json())

    return response_default


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> Response[ErrorBody | PutResult]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: str | Unset = UNSET,
    mode: str | Unset = "0600",
    create_only: WriteFileCreateOnly | Unset = UNSET,
    path: str,
    user: str | Unset = UNSET,
) -> Response[ErrorBody | PutResult]:
    """Write a whole file

     Replaces the file at `path` with the request body, or creates it.
    Needs the scope `DATA_PLANE_SCOPE_FILE_WRITE`. Missing parent
    directories are created with mode `0755`. An existing file is
    replaced only once the new content is durable, and a failed write
    leaves it unchanged. 200 means the file is on storage.

    A request carries a whole file of any size; the endpoint sets no
    limit on one request. A layer in front of it
    may; send a larger file as a resumable upload.

    Args:
        mode (str | Unset):  Default: '0600'.
        create_only (WriteFileCreateOnly | Unset):
        path (str):
        user (str | Unset):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorBody | PutResult]
    """

    kwargs = _get_kwargs(
        body=body,
        mode=mode,
        create_only=create_only,
        path=path,
        user=user,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    *,
    client: AuthenticatedClient | Client,
    body: str | Unset = UNSET,
    mode: str | Unset = "0600",
    create_only: WriteFileCreateOnly | Unset = UNSET,
    path: str,
    user: str | Unset = UNSET,
) -> ErrorBody | PutResult | None:
    """Write a whole file

     Replaces the file at `path` with the request body, or creates it.
    Needs the scope `DATA_PLANE_SCOPE_FILE_WRITE`. Missing parent
    directories are created with mode `0755`. An existing file is
    replaced only once the new content is durable, and a failed write
    leaves it unchanged. 200 means the file is on storage.

    A request carries a whole file of any size; the endpoint sets no
    limit on one request. A layer in front of it
    may; send a larger file as a resumable upload.

    Args:
        mode (str | Unset):  Default: '0600'.
        create_only (WriteFileCreateOnly | Unset):
        path (str):
        user (str | Unset):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorBody | PutResult
    """

    return sync_detailed(
        client=client,
        body=body,
        mode=mode,
        create_only=create_only,
        path=path,
        user=user,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: str | Unset = UNSET,
    mode: str | Unset = "0600",
    create_only: WriteFileCreateOnly | Unset = UNSET,
    path: str,
    user: str | Unset = UNSET,
) -> Response[ErrorBody | PutResult]:
    """Write a whole file

     Replaces the file at `path` with the request body, or creates it.
    Needs the scope `DATA_PLANE_SCOPE_FILE_WRITE`. Missing parent
    directories are created with mode `0755`. An existing file is
    replaced only once the new content is durable, and a failed write
    leaves it unchanged. 200 means the file is on storage.

    A request carries a whole file of any size; the endpoint sets no
    limit on one request. A layer in front of it
    may; send a larger file as a resumable upload.

    Args:
        mode (str | Unset):  Default: '0600'.
        create_only (WriteFileCreateOnly | Unset):
        path (str):
        user (str | Unset):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorBody | PutResult]
    """

    kwargs = _get_kwargs(
        body=body,
        mode=mode,
        create_only=create_only,
        path=path,
        user=user,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    *,
    client: AuthenticatedClient | Client,
    body: str | Unset = UNSET,
    mode: str | Unset = "0600",
    create_only: WriteFileCreateOnly | Unset = UNSET,
    path: str,
    user: str | Unset = UNSET,
) -> ErrorBody | PutResult | None:
    """Write a whole file

     Replaces the file at `path` with the request body, or creates it.
    Needs the scope `DATA_PLANE_SCOPE_FILE_WRITE`. Missing parent
    directories are created with mode `0755`. An existing file is
    replaced only once the new content is durable, and a failed write
    leaves it unchanged. 200 means the file is on storage.

    A request carries a whole file of any size; the endpoint sets no
    limit on one request. A layer in front of it
    may; send a larger file as a resumable upload.

    Args:
        mode (str | Unset):  Default: '0600'.
        create_only (WriteFileCreateOnly | Unset):
        path (str):
        user (str | Unset):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorBody | PutResult
    """

    return (
        await asyncio_detailed(
            client=client,
            body=body,
            mode=mode,
            create_only=create_only,
            path=path,
            user=user,
        )
    ).parsed
