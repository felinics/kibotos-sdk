from http import HTTPStatus
from typing import Any, cast
from urllib.parse import quote

import httpx2

from ...client import AuthenticatedClient, Client
from ...models.error_body import ErrorBody
from ...types import Response


def _get_kwargs(
    upload_id: str,
    *,
    upload_draft_interop_version: int,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}
    headers["Upload-Draft-Interop-Version"] = str(upload_draft_interop_version)

    _kwargs: dict[str, Any] = {
        "method": "delete",
        "url": "/v1/uploads/{upload_id}".format(
            upload_id=quote(str(upload_id), safe=""),
        ),
    }

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> Any | ErrorBody:
    if response.status_code == 204:
        response_204 = cast(Any, None)
        return response_204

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
) -> Response[Any | ErrorBody]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    upload_id: str,
    *,
    client: AuthenticatedClient | Client,
    upload_draft_interop_version: int,
) -> Response[Any | ErrorBody]:
    """Cancel an upload (experimental)

     Cancels the upload and releases what it holds. The file at the path is
    not touched.

    Args:
        upload_id (str):
        upload_draft_interop_version (int):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Any | ErrorBody]
    """

    kwargs = _get_kwargs(
        upload_id=upload_id,
        upload_draft_interop_version=upload_draft_interop_version,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    upload_id: str,
    *,
    client: AuthenticatedClient | Client,
    upload_draft_interop_version: int,
) -> Any | ErrorBody | None:
    """Cancel an upload (experimental)

     Cancels the upload and releases what it holds. The file at the path is
    not touched.

    Args:
        upload_id (str):
        upload_draft_interop_version (int):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Any | ErrorBody
    """

    return sync_detailed(
        upload_id=upload_id,
        client=client,
        upload_draft_interop_version=upload_draft_interop_version,
    ).parsed


async def asyncio_detailed(
    upload_id: str,
    *,
    client: AuthenticatedClient | Client,
    upload_draft_interop_version: int,
) -> Response[Any | ErrorBody]:
    """Cancel an upload (experimental)

     Cancels the upload and releases what it holds. The file at the path is
    not touched.

    Args:
        upload_id (str):
        upload_draft_interop_version (int):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Any | ErrorBody]
    """

    kwargs = _get_kwargs(
        upload_id=upload_id,
        upload_draft_interop_version=upload_draft_interop_version,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    upload_id: str,
    *,
    client: AuthenticatedClient | Client,
    upload_draft_interop_version: int,
) -> Any | ErrorBody | None:
    """Cancel an upload (experimental)

     Cancels the upload and releases what it holds. The file at the path is
    not touched.

    Args:
        upload_id (str):
        upload_draft_interop_version (int):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Any | ErrorBody
    """

    return (
        await asyncio_detailed(
            upload_id=upload_id,
            client=client,
            upload_draft_interop_version=upload_draft_interop_version,
        )
    ).parsed
