from __future__ import annotations

from collections.abc import Mapping, Sequence
from typing import Any

from ..._convert import given, request_key, with_labels
from ..._gen.v1.api.workspaces import create_workspace, get_workspace, list_workspaces
from ..._gen.v1.models.guest_condition import GuestCondition
from ..._gen.v1.models.workspace_network_create_input import WorkspaceNetworkCreateInput
from ..._gen.v1.models.workspace_resources_input import WorkspaceResourcesInput
from ..._gen.v1.models.workspace_status import WorkspaceStatus
from ..._pages import Page
from ..._wait import DEFAULT_READY_WAIT
from ..._workspace import PackInput, TemplateInput, TimeoutInput, VolumeInput, create_request
from ..http import AsyncHTTP
from ..pages import AsyncItems
from ..workspace import AsyncWorkspace


class AsyncWorkspaces:
    """Isolated Linux machines: ``client.workspaces``."""

    def __init__(self, http: AsyncHTTP) -> None:
        self._http = http

    async def create(
        self,
        template: TemplateInput,
        *,
        name: str | None = None,
        zone: str | None = None,
        resources: WorkspaceResourcesInput | Mapping[str, Any] | None = None,
        network: WorkspaceNetworkCreateInput | Mapping[str, Any] | None = None,
        volumes: Sequence[VolumeInput] | None = None,
        packs: Sequence[PackInput] | None = None,
        directories: Sequence[str] | None = None,
        timeout: TimeoutInput | None = None,
        labels: Mapping[str, str] | None = None,
        wait: bool = True,
        wait_timeout: float = DEFAULT_READY_WAIT,
        idempotency_key: str | None = None,
    ) -> AsyncWorkspace:
        """Creates a workspace and waits until it can be used.

        ``template`` is an ID, or ``{"id": ..., "tag": ...}``. ``timeout`` says when the workspace
        expires: ``{"seconds": 3600, "action": "stop"}``. With ``wait=False`` the workspace is
        returned at once, before it is ``available``.

        Raises ``UnexpectedStatusError`` when creating the workspace failed; ``error.resource`` has
        its ID and the reason.
        """
        body = create_request(
            template,
            name=name,
            zone=zone,
            resources=resources,
            network=network,
            volumes=volumes,
            packs=packs,
            directories=directories,
            timeout=timeout,
            labels=labels,
        )
        data = await self._http.call(
            create_workspace._get_kwargs(body=body, idempotency_key=request_key(idempotency_key)),
            create_workspace._parse_response,
        )
        workspace = AsyncWorkspace(self._http, data.id, data)
        if wait:
            await workspace.wait("available", timeout=wait_timeout)
        return workspace

    async def get(self, id: str) -> AsyncWorkspace:
        data = await self._http.call(get_workspace._get_kwargs(id), get_workspace._parse_response)
        return AsyncWorkspace(self._http, data.id, data)

    def ref(self, id: str) -> AsyncWorkspace:
        """A workspace of which only the ID is known, without a request.

        Its methods work. Its data is missing until you call ``refresh()``.
        """
        if not id:
            raise ValueError("an ID must not be empty")
        return AsyncWorkspace(self._http, id)

    async def list(
        self,
        *,
        status: WorkspaceStatus | None = None,
        guest_condition: GuestCondition | None = None,
        zone: str | None = None,
        labels: Mapping[str, str] | None = None,
        limit: int | None = None,
        page_token: str | None = None,
    ) -> Page[AsyncWorkspace]:
        """Lists workspaces, those that match all of the filters."""
        request = list_workspaces._get_kwargs(
            status=given(status),
            guest_condition=given(guest_condition),
            zone=given(zone),
            limit=given(limit),
            page_token=given(page_token),
        )
        page = await self._http.call(with_labels(request, labels), list_workspaces._parse_response)
        return Page(
            [AsyncWorkspace(self._http, data.id, data) for data in page.data],
            page.next_page_token,
            page.unavailable_zones,
        )

    def iterate(
        self,
        *,
        status: WorkspaceStatus | None = None,
        guest_condition: GuestCondition | None = None,
        zone: str | None = None,
        labels: Mapping[str, str] | None = None,
        page_size: int | None = None,
    ) -> AsyncItems[AsyncWorkspace]:
        """All workspaces that match, page by page."""
        return AsyncItems(
            lambda token: self.list(
                status=status,
                guest_condition=guest_condition,
                zone=zone,
                labels=labels,
                limit=page_size,
                page_token=token,
            )
        )
