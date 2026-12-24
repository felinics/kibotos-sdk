from __future__ import annotations

from collections.abc import Mapping, Sequence

from ..._convert import OMIT, Omit, given, nullable, optional, request_key, with_labels
from ..._gen.v1.api.volumes import (
    create_volume,
    delete_volume,
    get_volume,
    list_volumes,
    resize_volume,
    update_volume,
    wait_volume,
)
from ..._gen.v1.models.create_volume_request import CreateVolumeRequest
from ..._gen.v1.models.create_volume_request_labels_type_0 import CreateVolumeRequestLabelsType0
from ..._gen.v1.models.resize_volume_request import ResizeVolumeRequest
from ..._gen.v1.models.update_volume_request import UpdateVolumeRequest
from ..._gen.v1.models.update_volume_request_labels_type_0 import UpdateVolumeRequestLabelsType0
from ..._gen.v1.models.volume import Volume
from ..._gen.v1.models.volume_status import VolumeStatus
from ..._pages import Page
from ..._wait import DEFAULT_WAIT, Wait
from ..http import AsyncHTTP
from ..pages import AsyncItems
from ..wait import wait_for


class AsyncVolumes:
    """Disks that outlive workspaces: ``client.volumes``."""

    def __init__(self, http: AsyncHTTP) -> None:
        self._http = http

    async def create(
        self,
        size_gib: int,
        *,
        name: str | None = None,
        zone: str | None = None,
        labels: Mapping[str, str] | None = None,
        idempotency_key: str | None = None,
    ) -> Volume:
        """Creates a volume. It can be used once it is ``available``, see ``wait``."""
        body = CreateVolumeRequest(
            size_gib=size_gib,
            name=name,
            zone=zone,
            labels=optional(CreateVolumeRequestLabelsType0, labels),
        )
        return await self._http.call(
            create_volume._get_kwargs(body=body, idempotency_key=request_key(idempotency_key)),
            create_volume._parse_response,
        )

    async def get(self, id: str) -> Volume:
        return await self._http.call(get_volume._get_kwargs(id), get_volume._parse_response)

    async def list(
        self,
        *,
        zone: str | None = None,
        attached: bool | None = None,
        labels: Mapping[str, str] | None = None,
        limit: int | None = None,
        page_token: str | None = None,
    ) -> Page[Volume]:
        """Lists volumes, those that match all of the filters."""
        request = list_volumes._get_kwargs(
            zone=given(zone),
            attached=given(attached),
            limit=given(limit),
            page_token=given(page_token),
        )
        page = await self._http.call(with_labels(request, labels), list_volumes._parse_response)
        return Page(page.data, page.next_page_token, page.unavailable_zones)

    def iterate(
        self,
        *,
        zone: str | None = None,
        attached: bool | None = None,
        labels: Mapping[str, str] | None = None,
        page_size: int | None = None,
    ) -> AsyncItems[Volume]:
        """All volumes that match, page by page."""
        return AsyncItems(
            lambda token: self.list(
                zone=zone, attached=attached, labels=labels, limit=page_size, page_token=token
            )
        )

    async def update(
        self,
        id: str,
        *,
        name: str | Omit | None = OMIT,
        labels: Mapping[str, str | None] | None = None,
    ) -> Volume:
        """Changes the name, which None removes, and the given labels. None deletes a label."""
        body = UpdateVolumeRequest(
            name=nullable(name), labels=optional(UpdateVolumeRequestLabelsType0, labels)
        )
        return await self._http.call(
            update_volume._get_kwargs(id, body=body), update_volume._parse_response
        )

    async def resize(self, id: str, size_gib: int, *, idempotency_key: str | None = None) -> Volume:
        """Enlarges a volume. It cannot shrink."""
        return await self._http.call(
            resize_volume._get_kwargs(
                id,
                body=ResizeVolumeRequest(size_gib=size_gib),
                idempotency_key=request_key(idempotency_key),
            ),
            resize_volume._parse_response,
        )

    async def delete(self, id: str) -> Volume:
        """Deletes a volume and what is on it. It must not be attached to a workspace."""
        return await self._http.call(delete_volume._get_kwargs(id), delete_volume._parse_response)

    async def wait(
        self,
        id: str,
        status: VolumeStatus | str | Sequence[VolumeStatus | str] = "available",
        *,
        timeout: float = DEFAULT_WAIT,
    ) -> Volume:
        """Waits until the volume has the status, or one of several.

        Raises ``WaitTimeoutError`` after ``timeout`` seconds, and ``UnexpectedStatusError`` when
        the volume cannot reach the status any more.
        """
        wait = Wait(self._http.config, "volume", id, status, timeout)
        return await wait_for(
            self._http,
            wait,
            lambda seconds: wait_volume._get_kwargs(id, status=wait.statuses, timeout=seconds),
            wait_volume._parse_response,
        )
