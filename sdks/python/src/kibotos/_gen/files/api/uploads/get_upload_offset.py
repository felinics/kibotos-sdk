from http import HTTPStatus
from typing import Any
from urllib.parse import quote

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...types import Response


def _get_kwargs(
    upload_id: str,
    *,
    upload_draft_interop_version: int,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}
    headers["Upload-Draft-Interop-Version"] = str(upload_draft_interop_version)

    _kwargs: dict[str, Any] = {
        "method": "head",
        "url": "/v1/uploads/{upload_id}".format(
            upload_id=quote(str(upload_id), safe=""),
        ),
    }

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> Any | None:
    if response.status_code == 204:
        return None

    if response.status_code == 400:
        return None

    if response.status_code == 401:
        return None

    if response.status_code == 403:
        return None

    if response.status_code == 404:
        return None

    if response.status_code == 409:
        return None

    if response.status_code == 500:
        return None

    if response.status_code == 503:
        return None

    if client.raise_on_unexpected_status:
        raise errors.UnexpectedStatus(response.status_code, response.content)
    else:
        return None


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> Response[Any]:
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
) -> Response[Any]:
    """Read the state of an upload (experimental)

     Answers 204 with the upload's offset and state; send the rest of the
    file from that offset. A successful HEAD starts the upload's lifetime
    again.

    A failed HEAD has no body. Its status is the one the endpoint would
    answer to another method; a server error of the guest other than 503
    answers 500.

    Args:
        upload_id (str):
        upload_draft_interop_version (int):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Any]
    """

    kwargs = _get_kwargs(
        upload_id=upload_id,
        upload_draft_interop_version=upload_draft_interop_version,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


async def asyncio_detailed(
    upload_id: str,
    *,
    client: AuthenticatedClient | Client,
    upload_draft_interop_version: int,
) -> Response[Any]:
    """Read the state of an upload (experimental)

     Answers 204 with the upload's offset and state; send the rest of the
    file from that offset. A successful HEAD starts the upload's lifetime
    again.

    A failed HEAD has no body. Its status is the one the endpoint would
    answer to another method; a server error of the guest other than 503
    answers 500.

    Args:
        upload_id (str):
        upload_draft_interop_version (int):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Any]
    """

    kwargs = _get_kwargs(
        upload_id=upload_id,
        upload_draft_interop_version=upload_draft_interop_version,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)
