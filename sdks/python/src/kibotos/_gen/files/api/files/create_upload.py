from http import HTTPStatus
from typing import Any, cast

import httpx2

from ...client import AuthenticatedClient, Client
from ...models.create_upload_create_only import (
    CreateUploadCreateOnly,
)
from ...models.error_body import ErrorBody
from ...models.put_result import PutResult
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    body: str | Unset = UNSET,
    mode: str | Unset = "0600",
    create_only: CreateUploadCreateOnly | Unset = UNSET,
    path: str,
    user: str | Unset = UNSET,
    upload_draft_interop_version: int,
    upload_complete: str,
    upload_length: int | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}
    headers["Upload-Draft-Interop-Version"] = str(upload_draft_interop_version)

    headers["Upload-Complete"] = upload_complete

    if not isinstance(upload_length, Unset):
        headers["Upload-Length"] = str(upload_length)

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
        "method": "post",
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
) -> Any | ErrorBody | PutResult:
    if response.status_code == 200:
        response_200 = PutResult.from_dict(response.json())

        return response_200

    if response.status_code == 201:
        response_201 = cast(Any, None)
        return response_201

    if response.status_code == 400:
        response_400 = ErrorBody.from_dict(response.json())

        return response_400

    if response.status_code == 401:
        response_401 = ErrorBody.from_dict(response.json())

        return response_401

    if response.status_code == 403:
        response_403 = ErrorBody.from_dict(response.json())

        return response_403

    if response.status_code == 405:
        response_405 = ErrorBody.from_dict(response.json())

        return response_405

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
    *,
    client: AuthenticatedClient | Client,
    body: str | Unset = UNSET,
    mode: str | Unset = "0600",
    create_only: CreateUploadCreateOnly | Unset = UNSET,
    path: str,
    user: str | Unset = UNSET,
    upload_draft_interop_version: int,
    upload_complete: str,
    upload_length: int | Unset = UNSET,
) -> Response[Any | ErrorBody | PutResult]:
    """Create a resumable upload (experimental)

     Experimental: it may change incompatibly. Needs the scope `DATA_PLANE_SCOPE_FILE_WRITE`.

    Creates a resumable upload of the file at `path`, with the query of a
    whole-file PUT. The request body, which may be empty, is the first
    part. The file is written only when the upload completes: until then
    the path keeps what it had and its directory holds no trace of the
    upload.

    - With `Upload-Complete: ?0` the upload stays open and the response
      is 201 with its `Location`.
    - With `Upload-Complete: ?1` the body is the whole file; the file is
      written as a PUT would write it and the response is 200 with the
      PUT result.

    A creation that does not succeed leaves no upload behind. The guest
    writes an upload to an unnamed temporary file (`O_TMPFILE`); on a
    filesystem without them creation answers 405 and a whole-file PUT
    still works.

    Of the request headers, `Content-Type`, `Content-Encoding` and the
    `Upload-*` fields reach the guest.

    Args:
        mode (str | Unset):  Default: '0600'.
        create_only (CreateUploadCreateOnly | Unset):
        path (str):
        user (str | Unset):
        upload_draft_interop_version (int):
        upload_complete (str):
        upload_length (int | Unset):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Any | ErrorBody | PutResult]
    """

    kwargs = _get_kwargs(
        body=body,
        mode=mode,
        create_only=create_only,
        path=path,
        user=user,
        upload_draft_interop_version=upload_draft_interop_version,
        upload_complete=upload_complete,
        upload_length=upload_length,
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
    create_only: CreateUploadCreateOnly | Unset = UNSET,
    path: str,
    user: str | Unset = UNSET,
    upload_draft_interop_version: int,
    upload_complete: str,
    upload_length: int | Unset = UNSET,
) -> Any | ErrorBody | PutResult | None:
    """Create a resumable upload (experimental)

     Experimental: it may change incompatibly. Needs the scope `DATA_PLANE_SCOPE_FILE_WRITE`.

    Creates a resumable upload of the file at `path`, with the query of a
    whole-file PUT. The request body, which may be empty, is the first
    part. The file is written only when the upload completes: until then
    the path keeps what it had and its directory holds no trace of the
    upload.

    - With `Upload-Complete: ?0` the upload stays open and the response
      is 201 with its `Location`.
    - With `Upload-Complete: ?1` the body is the whole file; the file is
      written as a PUT would write it and the response is 200 with the
      PUT result.

    A creation that does not succeed leaves no upload behind. The guest
    writes an upload to an unnamed temporary file (`O_TMPFILE`); on a
    filesystem without them creation answers 405 and a whole-file PUT
    still works.

    Of the request headers, `Content-Type`, `Content-Encoding` and the
    `Upload-*` fields reach the guest.

    Args:
        mode (str | Unset):  Default: '0600'.
        create_only (CreateUploadCreateOnly | Unset):
        path (str):
        user (str | Unset):
        upload_draft_interop_version (int):
        upload_complete (str):
        upload_length (int | Unset):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Any | ErrorBody | PutResult
    """

    return sync_detailed(
        client=client,
        body=body,
        mode=mode,
        create_only=create_only,
        path=path,
        user=user,
        upload_draft_interop_version=upload_draft_interop_version,
        upload_complete=upload_complete,
        upload_length=upload_length,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient | Client,
    body: str | Unset = UNSET,
    mode: str | Unset = "0600",
    create_only: CreateUploadCreateOnly | Unset = UNSET,
    path: str,
    user: str | Unset = UNSET,
    upload_draft_interop_version: int,
    upload_complete: str,
    upload_length: int | Unset = UNSET,
) -> Response[Any | ErrorBody | PutResult]:
    """Create a resumable upload (experimental)

     Experimental: it may change incompatibly. Needs the scope `DATA_PLANE_SCOPE_FILE_WRITE`.

    Creates a resumable upload of the file at `path`, with the query of a
    whole-file PUT. The request body, which may be empty, is the first
    part. The file is written only when the upload completes: until then
    the path keeps what it had and its directory holds no trace of the
    upload.

    - With `Upload-Complete: ?0` the upload stays open and the response
      is 201 with its `Location`.
    - With `Upload-Complete: ?1` the body is the whole file; the file is
      written as a PUT would write it and the response is 200 with the
      PUT result.

    A creation that does not succeed leaves no upload behind. The guest
    writes an upload to an unnamed temporary file (`O_TMPFILE`); on a
    filesystem without them creation answers 405 and a whole-file PUT
    still works.

    Of the request headers, `Content-Type`, `Content-Encoding` and the
    `Upload-*` fields reach the guest.

    Args:
        mode (str | Unset):  Default: '0600'.
        create_only (CreateUploadCreateOnly | Unset):
        path (str):
        user (str | Unset):
        upload_draft_interop_version (int):
        upload_complete (str):
        upload_length (int | Unset):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[Any | ErrorBody | PutResult]
    """

    kwargs = _get_kwargs(
        body=body,
        mode=mode,
        create_only=create_only,
        path=path,
        user=user,
        upload_draft_interop_version=upload_draft_interop_version,
        upload_complete=upload_complete,
        upload_length=upload_length,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    *,
    client: AuthenticatedClient | Client,
    body: str | Unset = UNSET,
    mode: str | Unset = "0600",
    create_only: CreateUploadCreateOnly | Unset = UNSET,
    path: str,
    user: str | Unset = UNSET,
    upload_draft_interop_version: int,
    upload_complete: str,
    upload_length: int | Unset = UNSET,
) -> Any | ErrorBody | PutResult | None:
    """Create a resumable upload (experimental)

     Experimental: it may change incompatibly. Needs the scope `DATA_PLANE_SCOPE_FILE_WRITE`.

    Creates a resumable upload of the file at `path`, with the query of a
    whole-file PUT. The request body, which may be empty, is the first
    part. The file is written only when the upload completes: until then
    the path keeps what it had and its directory holds no trace of the
    upload.

    - With `Upload-Complete: ?0` the upload stays open and the response
      is 201 with its `Location`.
    - With `Upload-Complete: ?1` the body is the whole file; the file is
      written as a PUT would write it and the response is 200 with the
      PUT result.

    A creation that does not succeed leaves no upload behind. The guest
    writes an upload to an unnamed temporary file (`O_TMPFILE`); on a
    filesystem without them creation answers 405 and a whole-file PUT
    still works.

    Of the request headers, `Content-Type`, `Content-Encoding` and the
    `Upload-*` fields reach the guest.

    Args:
        mode (str | Unset):  Default: '0600'.
        create_only (CreateUploadCreateOnly | Unset):
        path (str):
        user (str | Unset):
        upload_draft_interop_version (int):
        upload_complete (str):
        upload_length (int | Unset):
        body (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Any | ErrorBody | PutResult
    """

    return (
        await asyncio_detailed(
            client=client,
            body=body,
            mode=mode,
            create_only=create_only,
            path=path,
            user=user,
            upload_draft_interop_version=upload_draft_interop_version,
            upload_complete=upload_complete,
            upload_length=upload_length,
        )
    ).parsed
