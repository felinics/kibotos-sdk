from http import HTTPStatus
from typing import Any, cast
from urllib.parse import quote

import httpx2

from ...client import AuthenticatedClient, Client
from ...models.error_body import ErrorBody
from ...models.put_result import PutResult
from ...types import UNSET, Response, Unset


def _get_kwargs(
    upload_id: str,
    *,
    body: str | Unset = UNSET,
    upload_offset: int,
    upload_complete: str,
    upload_length: int | Unset = UNSET,
    upload_draft_interop_version: int,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}
    headers["Upload-Offset"] = str(upload_offset)

    headers["Upload-Complete"] = upload_complete

    if not isinstance(upload_length, Unset):
        headers["Upload-Length"] = str(upload_length)

    headers["Upload-Draft-Interop-Version"] = str(upload_draft_interop_version)

    _kwargs: dict[str, Any] = {
        "method": "patch",
        "url": "/v1/uploads/{upload_id}".format(
            upload_id=quote(str(upload_id), safe=""),
        ),
    }

    if not isinstance(body, Unset):
        _kwargs["content"] = body.payload
    headers["Content-Type"] = "application/partial-upload"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> Any | ErrorBody | PutResult:
    if response.status_code == 200:
        response_200 = PutResult.from_dict(response.json())

        return response_200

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

    if response.status_code == 413:
        response_413 = ErrorBody.from_dict(response.json())

        return response_413

    if response.status_code == 415:
        response_415 = ErrorBody.from_dict(response.json())

        return response_415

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
) -> Response[Any | ErrorBody | PutResult]:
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
    body: str | Unset = UNSET,
    upload_offset: int,
    upload_complete: str,
    upload_length: int | Unset = UNSET,
    upload_draft_interop_version: int,
) -> Response[Any | ErrorBody | PutResult]:
    """Append a part to an upload (experimental)

     Appends the request body at `Upload-Offset`, which must be the
    upload's offset. A part may have any size and shares the Workspace's
    transfer budget with whole-file requests.

    - With `Upload-Complete: ?0` the upload stays open: 204.
    - With `Upload-Complete: ?1` the body ends the file, which is then
      written as a whole-file PUT would write it: 200 with the PUT result.

    A part that breaks off keeps the bytes that arrived; ask for the offset
    with HEAD and continue from there. A part that fails to be written to
    storage ends the upload. Once a completing part has arrived the upload
    is complete: any failure to write the file then answers with
    `Upload-Complete: ?1` and ends the upload. A completed upload keeps its result
    while it is kept: a PATCH at its final offset with an empty body and
    `Upload-Complete: ?1` (and, if given, the same `Upload-Length`)
    answers the final response again.

    Args:
        upload_id (str):
        upload_offset (int):
        upload_complete (str):
        upload_length (int | Unset):
        upload_draft_interop_version (int):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Any | ErrorBody | PutResult]
    """

    kwargs = _get_kwargs(
        upload_id=upload_id,
        body=body,
        upload_offset=upload_offset,
        upload_complete=upload_complete,
        upload_length=upload_length,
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
    body: str | Unset = UNSET,
    upload_offset: int,
    upload_complete: str,
    upload_length: int | Unset = UNSET,
    upload_draft_interop_version: int,
) -> Any | ErrorBody | PutResult | None:
    """Append a part to an upload (experimental)

     Appends the request body at `Upload-Offset`, which must be the
    upload's offset. A part may have any size and shares the Workspace's
    transfer budget with whole-file requests.

    - With `Upload-Complete: ?0` the upload stays open: 204.
    - With `Upload-Complete: ?1` the body ends the file, which is then
      written as a whole-file PUT would write it: 200 with the PUT result.

    A part that breaks off keeps the bytes that arrived; ask for the offset
    with HEAD and continue from there. A part that fails to be written to
    storage ends the upload. Once a completing part has arrived the upload
    is complete: any failure to write the file then answers with
    `Upload-Complete: ?1` and ends the upload. A completed upload keeps its result
    while it is kept: a PATCH at its final offset with an empty body and
    `Upload-Complete: ?1` (and, if given, the same `Upload-Length`)
    answers the final response again.

    Args:
        upload_id (str):
        upload_offset (int):
        upload_complete (str):
        upload_length (int | Unset):
        upload_draft_interop_version (int):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Any | ErrorBody | PutResult
    """

    return sync_detailed(
        upload_id=upload_id,
        client=client,
        body=body,
        upload_offset=upload_offset,
        upload_complete=upload_complete,
        upload_length=upload_length,
        upload_draft_interop_version=upload_draft_interop_version,
    ).parsed


async def asyncio_detailed(
    upload_id: str,
    *,
    client: AuthenticatedClient | Client,
    body: str | Unset = UNSET,
    upload_offset: int,
    upload_complete: str,
    upload_length: int | Unset = UNSET,
    upload_draft_interop_version: int,
) -> Response[Any | ErrorBody | PutResult]:
    """Append a part to an upload (experimental)

     Appends the request body at `Upload-Offset`, which must be the
    upload's offset. A part may have any size and shares the Workspace's
    transfer budget with whole-file requests.

    - With `Upload-Complete: ?0` the upload stays open: 204.
    - With `Upload-Complete: ?1` the body ends the file, which is then
      written as a whole-file PUT would write it: 200 with the PUT result.

    A part that breaks off keeps the bytes that arrived; ask for the offset
    with HEAD and continue from there. A part that fails to be written to
    storage ends the upload. Once a completing part has arrived the upload
    is complete: any failure to write the file then answers with
    `Upload-Complete: ?1` and ends the upload. A completed upload keeps its result
    while it is kept: a PATCH at its final offset with an empty body and
    `Upload-Complete: ?1` (and, if given, the same `Upload-Length`)
    answers the final response again.

    Args:
        upload_id (str):
        upload_offset (int):
        upload_complete (str):
        upload_length (int | Unset):
        upload_draft_interop_version (int):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Any | ErrorBody | PutResult]
    """

    kwargs = _get_kwargs(
        upload_id=upload_id,
        body=body,
        upload_offset=upload_offset,
        upload_complete=upload_complete,
        upload_length=upload_length,
        upload_draft_interop_version=upload_draft_interop_version,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    upload_id: str,
    *,
    client: AuthenticatedClient | Client,
    body: str | Unset = UNSET,
    upload_offset: int,
    upload_complete: str,
    upload_length: int | Unset = UNSET,
    upload_draft_interop_version: int,
) -> Any | ErrorBody | PutResult | None:
    """Append a part to an upload (experimental)

     Appends the request body at `Upload-Offset`, which must be the
    upload's offset. A part may have any size and shares the Workspace's
    transfer budget with whole-file requests.

    - With `Upload-Complete: ?0` the upload stays open: 204.
    - With `Upload-Complete: ?1` the body ends the file, which is then
      written as a whole-file PUT would write it: 200 with the PUT result.

    A part that breaks off keeps the bytes that arrived; ask for the offset
    with HEAD and continue from there. A part that fails to be written to
    storage ends the upload. Once a completing part has arrived the upload
    is complete: any failure to write the file then answers with
    `Upload-Complete: ?1` and ends the upload. A completed upload keeps its result
    while it is kept: a PATCH at its final offset with an empty body and
    `Upload-Complete: ?1` (and, if given, the same `Upload-Length`)
    answers the final response again.

    Args:
        upload_id (str):
        upload_offset (int):
        upload_complete (str):
        upload_length (int | Unset):
        upload_draft_interop_version (int):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Any | ErrorBody | PutResult
    """

    return (
        await asyncio_detailed(
            upload_id=upload_id,
            client=client,
            body=body,
            upload_offset=upload_offset,
            upload_complete=upload_complete,
            upload_length=upload_length,
            upload_draft_interop_version=upload_draft_interop_version,
        )
    ).parsed
