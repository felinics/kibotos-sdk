from __future__ import annotations

from ..._convert import given
from ..._gen.v1.api.zones import list_zones
from ..._gen.v1.models.zone import Zone
from ..._pages import Page
from ..http import AsyncHTTP
from ..pages import AsyncItems


class AsyncZones:
    """The places where workspaces run: ``client.zones``."""

    def __init__(self, http: AsyncHTTP) -> None:
        self._http = http

    async def list(self, *, limit: int | None = None, page_token: str | None = None) -> Page[Zone]:
        """Lists the zones your organization may use."""
        page = await self._http.call(
            list_zones._get_kwargs(limit=given(limit), page_token=given(page_token)),
            list_zones._parse_response,
        )
        return Page(page.data, page.next_page_token)

    def iterate(self, *, page_size: int | None = None) -> AsyncItems[Zone]:
        """All zones, page by page."""
        return AsyncItems(lambda token: self.list(limit=page_size, page_token=token))
