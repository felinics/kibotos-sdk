from http import HTTPStatus
from typing import Any, cast

import httpx2

from ...client import AuthenticatedClient, Client
from ...models.error_body import ErrorBody
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    path: str,
    user: str | Unset = UNSET,
    range_: str | Unset = UNSET,
    if_range: str | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}
    if not isinstance(range_, Unset):
        headers["Range"] = range_

    if not isinstance(if_range, Unset):
        headers["If-Range"] = if_range

    params: dict[str, Any] = {}

    params["path"] = path

    params["user"] = user

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "get",
        "url": "/v1/files",
        "params": params,
    }

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> ErrorBody | str:
    if response.status_code == 200:
        response_200 = cast(str, response.content)
        return response_200

    if response.status_code == 206:
        response_206 = cast(str, response.content)
        return response_206

    if response.status_code == 400:
        response_400 = ErrorBody.from_dict(response.json())

        return response_400

    if response.status_code == 401:
        response_401 = ErrorBody.from_dict(response.json())

        return response_401

    if response.status_code == 403:
        response_403 = ErrorBody.from_dict(response.json())

        return response_403

    if response.status_code == 404:
        response_404 = ErrorBody.from_dict(response.json())

        return response_404

    if response.status_code == 409:
        response_409 = ErrorBody.from_dict(response.json())

        return response_409

    if response.status_code == 416:
        response_416 = ErrorBody.from_dict(response.json())

        return response_416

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
) -> Response[ErrorBody | str]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient | Client,
    path: str,
    user: str | Unset = UNSET,
    range_: str | Unset = UNSET,
    if_range: str | Unset = UNSET,
) -> Response[ErrorBody | str]:
    """Read a file

     Reads one regular file, whole or as one byte range. Needs the scope
    `DATA_PLANE_SCOPE_FILE_READ`.

    The response always declares `Content-Length`. Once the status is
    sent the transfer can still end early (the caller stops reading, the
    guest stops sending, or the session is revoked); the response then
    ends without an error body, and a body shorter than `Content-Length`
    tells the caller it is incomplete.

    Of the request headers, only `Range` and `If-Range` reach the guest.

    Args:
        path (str):
        user (str | Unset):
        range_ (str | Unset):
        if_range (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorBody | str]
    """

    kwargs = _get_kwargs(
        path=path,
        user=user,
        range_=range_,
        if_range=if_range,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    *,
    client: AuthenticatedClient | Client,
    path: str,
    user: str | Unset = UNSET,
    range_: str | Unset = UNSET,
    if_range: str | Unset = UNSET,
) -> ErrorBody | str | None:
    """Read a file

     Reads one regular file, whole or as one byte range. Needs the scope
    `DATA_PLANE_SCOPE_FILE_READ`.

    The response always declares `Content-Length`. Once the status is
    sent the transfer can still end early (the caller stops reading, the
    guest stops sending, or the session is revoked); the response then
    ends without an error body, and a body shorter than `Content-Length`
    tells the caller it is incomplete.

    Of the request headers, only `Range` and `If-Range` reach the guest.

    Args:
        path (str):
        user (str | Unset):
        range_ (str | Unset):
        if_range (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorBody | str
    """

    return sync_detailed(
        client=client,
        path=path,
        user=user,
        range_=range_,
        if_range=if_range,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient | Client,
    path: str,
    user: str | Unset = UNSET,
    range_: str | Unset = UNSET,
    if_range: str | Unset = UNSET,
) -> Response[ErrorBody | str]:
    """Read a file

     Reads one regular file, whole or as one byte range. Needs the scope
    `DATA_PLANE_SCOPE_FILE_READ`.

    The response always declares `Content-Length`. Once the status is
    sent the transfer can still end early (the caller stops reading, the
    guest stops sending, or the session is revoked); the response then
    ends without an error body, and a body shorter than `Content-Length`
    tells the caller it is incomplete.

    Of the request headers, only `Range` and `If-Range` reach the guest.

    Args:
        path (str):
        user (str | Unset):
        range_ (str | Unset):
        if_range (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorBody | str]
    """

    kwargs = _get_kwargs(
        path=path,
        user=user,
        range_=range_,
        if_range=if_range,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    *,
    client: AuthenticatedClient | Client,
    path: str,
    user: str | Unset = UNSET,
    range_: str | Unset = UNSET,
    if_range: str | Unset = UNSET,
) -> ErrorBody | str | None:
    """Read a file

     Reads one regular file, whole or as one byte range. Needs the scope
    `DATA_PLANE_SCOPE_FILE_READ`.

    The response always declares `Content-Length`. Once the status is
    sent the transfer can still end early (the caller stops reading, the
    guest stops sending, or the session is revoked); the response then
    ends without an error body, and a body shorter than `Content-Length`
    tells the caller it is incomplete.

    Of the request headers, only `Range` and `If-Range` reach the guest.

    Args:
        path (str):
        user (str | Unset):
        range_ (str | Unset):
        if_range (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorBody | str
    """

    return (
        await asyncio_detailed(
            client=client,
            path=path,
            user=user,
            range_=range_,
            if_range=if_range,
        )
    ).parsed
