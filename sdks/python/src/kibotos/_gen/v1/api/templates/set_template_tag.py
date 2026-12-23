from http import HTTPStatus
from typing import Any
from urllib.parse import quote

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.error_response import ErrorResponse
from ...models.set_template_tag_request import SetTemplateTagRequest
from ...models.template_tag import TemplateTag
from ...types import UNSET, Response, Unset


def _get_kwargs(
    id: str,
    tag: str,
    *,
    body: SetTemplateTagRequest,
    idempotency_key: str | Unset = UNSET,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}
    if not isinstance(idempotency_key, Unset):
        headers["Idempotency-Key"] = idempotency_key

    _kwargs: dict[str, Any] = {
        "method": "put",
        "url": "/v1/templates/{id}/tags/{tag}".format(
            id=quote(str(id), safe=""),
            tag=quote(str(tag), safe=""),
        ),
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> ErrorResponse | TemplateTag | None:
    if response.status_code == 200:
        response_200 = TemplateTag.from_dict(response.json())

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

    if response.status_code == 501:
        response_501 = ErrorResponse.from_dict(response.json())

        return response_501

    if response.status_code == 503:
        response_503 = ErrorResponse.from_dict(response.json())

        return response_503

    if client.raise_on_unexpected_status:
        raise errors.UnexpectedStatus(response.status_code, response.content)
    else:
        return None


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> Response[ErrorResponse | TemplateTag]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    id: str,
    tag: str,
    *,
    client: AuthenticatedClient,
    body: SetTemplateTagRequest,
    idempotency_key: str | Unset = UNSET,
) -> Response[ErrorResponse | TemplateTag]:
    """Set a template tag

     Supply either the expected revision or expect_absent=true. A changed binding returns 409 conflict.
    Requires templates:write.

    Args:
        id (str):
        tag (str):
        idempotency_key (str | Unset):
        body (SetTemplateTagRequest): Points a template tag at a revision. Send exactly one of
            `expected_revision` and `expect_absent: true`.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | TemplateTag]
    """

    kwargs = _get_kwargs(
        id=id,
        tag=tag,
        body=body,
        idempotency_key=idempotency_key,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    id: str,
    tag: str,
    *,
    client: AuthenticatedClient,
    body: SetTemplateTagRequest,
    idempotency_key: str | Unset = UNSET,
) -> ErrorResponse | TemplateTag | None:
    """Set a template tag

     Supply either the expected revision or expect_absent=true. A changed binding returns 409 conflict.
    Requires templates:write.

    Args:
        id (str):
        tag (str):
        idempotency_key (str | Unset):
        body (SetTemplateTagRequest): Points a template tag at a revision. Send exactly one of
            `expected_revision` and `expect_absent: true`.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | TemplateTag
    """

    return sync_detailed(
        id=id,
        tag=tag,
        client=client,
        body=body,
        idempotency_key=idempotency_key,
    ).parsed


async def asyncio_detailed(
    id: str,
    tag: str,
    *,
    client: AuthenticatedClient,
    body: SetTemplateTagRequest,
    idempotency_key: str | Unset = UNSET,
) -> Response[ErrorResponse | TemplateTag]:
    """Set a template tag

     Supply either the expected revision or expect_absent=true. A changed binding returns 409 conflict.
    Requires templates:write.

    Args:
        id (str):
        tag (str):
        idempotency_key (str | Unset):
        body (SetTemplateTagRequest): Points a template tag at a revision. Send exactly one of
            `expected_revision` and `expect_absent: true`.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ErrorResponse | TemplateTag]
    """

    kwargs = _get_kwargs(
        id=id,
        tag=tag,
        body=body,
        idempotency_key=idempotency_key,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    id: str,
    tag: str,
    *,
    client: AuthenticatedClient,
    body: SetTemplateTagRequest,
    idempotency_key: str | Unset = UNSET,
) -> ErrorResponse | TemplateTag | None:
    """Set a template tag

     Supply either the expected revision or expect_absent=true. A changed binding returns 409 conflict.
    Requires templates:write.

    Args:
        id (str):
        tag (str):
        idempotency_key (str | Unset):
        body (SetTemplateTagRequest): Points a template tag at a revision. Send exactly one of
            `expected_revision` and `expect_absent: true`.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ErrorResponse | TemplateTag
    """

    return (
        await asyncio_detailed(
            id=id,
            tag=tag,
            client=client,
            body=body,
            idempotency_key=idempotency_key,
        )
    ).parsed
