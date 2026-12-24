# Written by scripts/sync.py from _async/resources/zones.py. DO NOT EDIT.
from __future__ import annotations

from ..._convert import given
from ..._gen.v1.api.zones import list_zones
from ..._gen.v1.models.zone import Zone
from ..._pages import Page
from ..http import HTTP
from ..pages import Items


class Zones:
    """The places where workspaces run: ``client.zones``."""

    def __init__(self, http: HTTP) -> None:
        self._http = http

    def list(self, *, limit: int | None = None, page_token: str | None = None) -> Page[Zone]:
        """Lists the zones your organization may use."""
        page = self._http.call(
            list_zones._get_kwargs(limit=given(limit), page_token=given(page_token)),
            list_zones._parse_response,
        )
        return Page(page.data, page.next_page_token)

    def iterate(self, *, page_size: int | None = None) -> Items[Zone]:
        """All zones, page by page."""
        return Items(lambda token: self.list(limit=page_size, page_token=token))
