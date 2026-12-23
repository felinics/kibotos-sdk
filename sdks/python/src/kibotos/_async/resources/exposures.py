from __future__ import annotations

from ..._convert import given, request_key
from ..._gen.v1.api.exposures import (
    create_exposure,
    get_exposure,
    list_exposures,
    revoke_exposure,
)
from ..._gen.v1.models.create_exposure_request import CreateExposureRequest
from ..._gen.v1.models.exposure import Exposure
from ..._pages import Page
from ..http import AsyncHTTP
from ..pages import AsyncItems


class AsyncExposures:
    """Public URLs of ports of workspaces: ``client.exposures``."""

    def __init__(self, http: AsyncHTTP) -> None:
        self._http = http

    async def create(
        self,
        workspace_id: str,
        port: int,
        *,
        ttl_seconds: int | None = None,
        idempotency_key: str | None = None,
    ) -> Exposure:
        """Makes a port reachable at a public HTTPS URL. The same as ``workspace.expose``."""
        return await self._http.call(
            create_exposure._get_kwargs(
                workspace_id,
                body=CreateExposureRequest(port=port, ttl_seconds=ttl_seconds),
                idempotency_key=request_key(idempotency_key),
            ),
            create_exposure._parse_response,
        )

    async def get(self, workspace_id: str, exposure_id: str) -> Exposure:
        return await self._http.call(
            get_exposure._get_kwargs(workspace_id, exposure_id), get_exposure._parse_response
        )

    async def list(
        self,
        workspace_id: str,
        *,
        include_revoked: bool | None = None,
        limit: int | None = None,
        page_token: str | None = None,
    ) -> Page[Exposure]:
        """Lists the public URLs of a workspace."""
        page = await self._http.call(
            list_exposures._get_kwargs(
                workspace_id,
                include_revoked=given(include_revoked),
                limit=given(limit),
                page_token=given(page_token),
            ),
            list_exposures._parse_response,
        )
        return Page(page.data, page.next_page_token)

    def iterate(
        self,
        workspace_id: str,
        *,
        include_revoked: bool | None = None,
        page_size: int | None = None,
    ) -> AsyncItems[Exposure]:
        """All public URLs of a workspace, page by page."""
        return AsyncItems(
            lambda token: self.list(
                workspace_id, include_revoked=include_revoked, limit=page_size, page_token=token
            )
        )

    async def revoke(self, workspace_id: str, exposure_id: str) -> Exposure:
        """Ends a public URL."""
        return await self._http.call(
            revoke_exposure._get_kwargs(workspace_id, exposure_id),
            revoke_exposure._parse_response,
        )
