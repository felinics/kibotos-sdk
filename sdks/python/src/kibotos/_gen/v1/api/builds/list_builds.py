from http import HTTPStatus
from typing import Any

import httpx2

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.build_kind import BuildKind
from ...models.build_page import BuildPage
from ...models.build_status import BuildStatus
from ...models.error_response import ErrorResponse
from ...types import UNSET, Response, Unset


def _get_kwargs(
    *,
    kind: BuildKind | Unset = UNSET,
    status: BuildStatus | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> dict[str, Any]:

    params: dict[str, Any] = {}

    json_kind: str | Unset = UNSET
    if not isinstance(kind, Unset):
        json_kind = kind

    params["kind"] = json_kind

    json_status: str | Unset = UNSET
    if not isinstance(status, Unset):
        json_status = status

    params["status"] = json_status

    params["zone"] = zone

    params["limit"] = limit

    params["page_token"] = page_token

    params = {k: v for k, v in params.items() if v is not UNSET and v is not None}

    _kwargs: dict[str, Any] = {
        "method": "get",
        "url": "/v1/builds",
        "params": params,
    }

    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> BuildPage | ErrorResponse | None:
    if response.status_code == 200:
        response_200 = BuildPage.from_dict(response.json())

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

    if response.status_code == 503:
        response_503 = ErrorResponse.from_dict(response.json())

        return response_503

    if client.raise_on_unexpected_status:
        raise errors.UnexpectedStatus(response.status_code, response.content)
    else:
        return None


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx2.Response
) -> Response[BuildPage | ErrorResponse]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    *,
    client: AuthenticatedClient,
    kind: BuildKind | Unset = UNSET,
    status: BuildStatus | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> Response[BuildPage | ErrorResponse]:
    """List builds

     List the builds of the organization, zone by zone and oldest first. Shows templates with
    templates:read and Packs with packs:read. Builds stay listed after they have ended, but not for a
    guaranteed time.

    Args:
        kind (BuildKind | Unset): What a build produces: a `template` or a `pack`. The image of a
            `pack` needs the labels `app.kibotos.pack.schema=v1` and `app.kibotos.pack.mount=<name>`,
            which mounts it at `/opt/kibotos/packs/<name>` in a workspace.
        status (BuildStatus | Unset): Status of a build. `preparing`: its workspace is starting,
            or the zone has no room for it yet. `awaiting_start`: its workspace is ready. Upload the
            archive, if the source is one, and start the build. `building`: the image is being built.
            `publishing`: the image is being checked and pushed. `registering`: the template or Pack
            is being registered. `succeeded`, `failed` and `canceled` are final.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[BuildPage | ErrorResponse]
    """

    kwargs = _get_kwargs(
        kind=kind,
        status=status,
        zone=zone,
        limit=limit,
        page_token=page_token,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    *,
    client: AuthenticatedClient,
    kind: BuildKind | Unset = UNSET,
    status: BuildStatus | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> BuildPage | ErrorResponse | None:
    """List builds

     List the builds of the organization, zone by zone and oldest first. Shows templates with
    templates:read and Packs with packs:read. Builds stay listed after they have ended, but not for a
    guaranteed time.

    Args:
        kind (BuildKind | Unset): What a build produces: a `template` or a `pack`. The image of a
            `pack` needs the labels `app.kibotos.pack.schema=v1` and `app.kibotos.pack.mount=<name>`,
            which mounts it at `/opt/kibotos/packs/<name>` in a workspace.
        status (BuildStatus | Unset): Status of a build. `preparing`: its workspace is starting,
            or the zone has no room for it yet. `awaiting_start`: its workspace is ready. Upload the
            archive, if the source is one, and start the build. `building`: the image is being built.
            `publishing`: the image is being checked and pushed. `registering`: the template or Pack
            is being registered. `succeeded`, `failed` and `canceled` are final.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        BuildPage | ErrorResponse
    """

    return sync_detailed(
        client=client,
        kind=kind,
        status=status,
        zone=zone,
        limit=limit,
        page_token=page_token,
    ).parsed


async def asyncio_detailed(
    *,
    client: AuthenticatedClient,
    kind: BuildKind | Unset = UNSET,
    status: BuildStatus | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> Response[BuildPage | ErrorResponse]:
    """List builds

     List the builds of the organization, zone by zone and oldest first. Shows templates with
    templates:read and Packs with packs:read. Builds stay listed after they have ended, but not for a
    guaranteed time.

    Args:
        kind (BuildKind | Unset): What a build produces: a `template` or a `pack`. The image of a
            `pack` needs the labels `app.kibotos.pack.schema=v1` and `app.kibotos.pack.mount=<name>`,
            which mounts it at `/opt/kibotos/packs/<name>` in a workspace.
        status (BuildStatus | Unset): Status of a build. `preparing`: its workspace is starting,
            or the zone has no room for it yet. `awaiting_start`: its workspace is ready. Upload the
            archive, if the source is one, and start the build. `building`: the image is being built.
            `publishing`: the image is being checked and pushed. `registering`: the template or Pack
            is being registered. `succeeded`, `failed` and `canceled` are final.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[BuildPage | ErrorResponse]
    """

    kwargs = _get_kwargs(
        kind=kind,
        status=status,
        zone=zone,
        limit=limit,
        page_token=page_token,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    *,
    client: AuthenticatedClient,
    kind: BuildKind | Unset = UNSET,
    status: BuildStatus | Unset = UNSET,
    zone: str | Unset = UNSET,
    limit: int | Unset = UNSET,
    page_token: str | Unset = UNSET,
) -> BuildPage | ErrorResponse | None:
    """List builds

     List the builds of the organization, zone by zone and oldest first. Shows templates with
    templates:read and Packs with packs:read. Builds stay listed after they have ended, but not for a
    guaranteed time.

    Args:
        kind (BuildKind | Unset): What a build produces: a `template` or a `pack`. The image of a
            `pack` needs the labels `app.kibotos.pack.schema=v1` and `app.kibotos.pack.mount=<name>`,
            which mounts it at `/opt/kibotos/packs/<name>` in a workspace.
        status (BuildStatus | Unset): Status of a build. `preparing`: its workspace is starting,
            or the zone has no room for it yet. `awaiting_start`: its workspace is ready. Upload the
            archive, if the source is one, and start the build. `building`: the image is being built.
            `publishing`: the image is being checked and pushed. `registering`: the template or Pack
            is being registered. `succeeded`, `failed` and `canceled` are final.
        zone (str | Unset):
        limit (int | Unset):
        page_token (str | Unset):

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx2.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        BuildPage | ErrorResponse
    """

    return (
        await asyncio_detailed(
            client=client,
            kind=kind,
            status=status,
            zone=zone,
            limit=limit,
            page_token=page_token,
        )
    ).parsed
