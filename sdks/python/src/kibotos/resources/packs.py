"""Packs resource for sync and async Kibotos clients."""

from __future__ import annotations

from collections.abc import Sequence

from .._transport import (
    AsyncTransport,
    SyncTransport,
    config_body,
    encode_path_segment,
    query_params,
)
from ..models import Pack, PackPage, PackRevision, PackTag


def _pack_path(pack_id: str) -> str:
    return f"/packs/{encode_path_segment(pack_id)}"


class PacksResource:
    def __init__(self, transport: SyncTransport) -> None:
        self._transport = transport

    def list(
        self,
        *,
        zone: str | None = None,
        limit: int | None = None,
        page_token: str | None = None,
    ) -> PackPage:
        data = self._transport.request(
            "GET", "/packs", params=query_params(zone=zone, limit=limit, page_token=page_token),
        )
        return PackPage.model_validate(data)

    def get(self, pack_id: str) -> Pack:
        data = self._transport.request("GET", f"/packs/{encode_path_segment(pack_id)}")
        return Pack.model_validate(data)

    def get_revision(self, pack_id: str, revision_id: str) -> PackRevision:
        data = self._transport.request(
            "GET", f"/packs/{encode_path_segment(pack_id)}/revisions/"
            f"{encode_path_segment(revision_id)}",
        )
        return PackRevision.model_validate(data)

    def create(
        self,
        *,
        display_name: str,
        description: str,
        repository: str,
        digest: str,
        zone: str | None = None,
        tags: Sequence[str] | None = None,
        idempotency_key: str | None = None,
    ) -> PackRevision:
        """Publish an organization Pack and return its first revision.

        The ID of the Pack is in ``pack_id``.
        """
        body = config_body(
            display_name=display_name,
            description=description,
            repository=repository,
            digest=digest,
            zone=zone,
            tags=list(tags) if tags is not None else None,
        )
        data = self._transport.request(
            "POST", "/packs", json_body=body, idempotency_key=idempotency_key
        )
        return PackRevision.model_validate(data)

    def delete(self, pack_id: str, *, idempotency_key: str | None = None) -> None:
        """Delete an organization Pack that has no revisions left."""
        self._transport.request(
            "DELETE", _pack_path(pack_id), idempotency_key=idempotency_key, use_idempotency=True
        )

    def create_revision(
        self,
        pack_id: str,
        *,
        repository: str,
        digest: str,
        display_name: str | None = None,
        description: str | None = None,
        tags: Sequence[str] | None = None,
        idempotency_key: str | None = None,
    ) -> PackRevision:
        body = config_body(
            repository=repository,
            digest=digest,
            display_name=display_name,
            description=description,
            tags=list(tags) if tags is not None else None,
        )
        data = self._transport.request(
            "POST",
            f"{_pack_path(pack_id)}/revisions",
            json_body=body,
            idempotency_key=idempotency_key,
        )
        return PackRevision.model_validate(data)

    def delete_revision(
        self, pack_id: str, revision_id: str, *, idempotency_key: str | None = None
    ) -> None:
        """Delete a revision that no tag and no workspace refers to."""
        path = f"{_pack_path(pack_id)}/revisions/{encode_path_segment(revision_id)}"
        self._transport.request(
            "DELETE", path, idempotency_key=idempotency_key, use_idempotency=True
        )

    def set_tag(
        self,
        pack_id: str,
        tag: str,
        *,
        revision: str,
        expected_revision: str | None = None,
        expect_absent: bool | None = None,
        idempotency_key: str | None = None,
    ) -> PackTag:
        """Point a tag at a revision.

        Pass ``expected_revision`` to move a tag, or ``expect_absent=True`` for a new one.
        """
        body = config_body(
            revision=revision, expected_revision=expected_revision, expect_absent=expect_absent
        )
        data = self._transport.request(
            "PUT",
            f"{_pack_path(pack_id)}/tags/{encode_path_segment(tag)}",
            json_body=body,
            idempotency_key=idempotency_key,
            use_idempotency=True,
        )
        return PackTag.model_validate(data)

    def delete_tag(
        self,
        pack_id: str,
        tag: str,
        *,
        expected_revision: str,
        idempotency_key: str | None = None,
    ) -> None:
        self._transport.request(
            "DELETE",
            f"{_pack_path(pack_id)}/tags/{encode_path_segment(tag)}",
            params=[("expected_revision", expected_revision)],
            idempotency_key=idempotency_key,
            use_idempotency=True,
        )


class AsyncPacksResource:
    def __init__(self, transport: AsyncTransport) -> None:
        self._transport = transport

    async def list(
        self,
        *,
        zone: str | None = None,
        limit: int | None = None,
        page_token: str | None = None,
    ) -> PackPage:
        data = await self._transport.request(
            "GET", "/packs", params=query_params(zone=zone, limit=limit, page_token=page_token),
        )
        return PackPage.model_validate(data)

    async def get(self, pack_id: str) -> Pack:
        data = await self._transport.request("GET", f"/packs/{encode_path_segment(pack_id)}")
        return Pack.model_validate(data)

    async def get_revision(self, pack_id: str, revision_id: str) -> PackRevision:
        data = await self._transport.request(
            "GET", f"/packs/{encode_path_segment(pack_id)}/revisions/"
            f"{encode_path_segment(revision_id)}",
        )
        return PackRevision.model_validate(data)

    async def create(
        self,
        *,
        display_name: str,
        description: str,
        repository: str,
        digest: str,
        zone: str | None = None,
        tags: Sequence[str] | None = None,
        idempotency_key: str | None = None,
    ) -> PackRevision:
        """Publish an organization Pack and return its first revision.

        The ID of the Pack is in ``pack_id``.
        """
        body = config_body(
            display_name=display_name,
            description=description,
            repository=repository,
            digest=digest,
            zone=zone,
            tags=list(tags) if tags is not None else None,
        )
        data = await self._transport.request(
            "POST", "/packs", json_body=body, idempotency_key=idempotency_key
        )
        return PackRevision.model_validate(data)

    async def delete(self, pack_id: str, *, idempotency_key: str | None = None) -> None:
        """Delete an organization Pack that has no revisions left."""
        await self._transport.request(
            "DELETE", _pack_path(pack_id), idempotency_key=idempotency_key, use_idempotency=True
        )

    async def create_revision(
        self,
        pack_id: str,
        *,
        repository: str,
        digest: str,
        display_name: str | None = None,
        description: str | None = None,
        tags: Sequence[str] | None = None,
        idempotency_key: str | None = None,
    ) -> PackRevision:
        body = config_body(
            repository=repository,
            digest=digest,
            display_name=display_name,
            description=description,
            tags=list(tags) if tags is not None else None,
        )
        data = await self._transport.request(
            "POST",
            f"{_pack_path(pack_id)}/revisions",
            json_body=body,
            idempotency_key=idempotency_key,
        )
        return PackRevision.model_validate(data)

    async def delete_revision(
        self, pack_id: str, revision_id: str, *, idempotency_key: str | None = None
    ) -> None:
        """Delete a revision that no tag and no workspace refers to."""
        path = f"{_pack_path(pack_id)}/revisions/{encode_path_segment(revision_id)}"
        await self._transport.request(
            "DELETE", path, idempotency_key=idempotency_key, use_idempotency=True
        )

    async def set_tag(
        self,
        pack_id: str,
        tag: str,
        *,
        revision: str,
        expected_revision: str | None = None,
        expect_absent: bool | None = None,
        idempotency_key: str | None = None,
    ) -> PackTag:
        """Point a tag at a revision.

        Pass ``expected_revision`` to move a tag, or ``expect_absent=True`` for a new one.
        """
        body = config_body(
            revision=revision, expected_revision=expected_revision, expect_absent=expect_absent
        )
        data = await self._transport.request(
            "PUT",
            f"{_pack_path(pack_id)}/tags/{encode_path_segment(tag)}",
            json_body=body,
            idempotency_key=idempotency_key,
            use_idempotency=True,
        )
        return PackTag.model_validate(data)

    async def delete_tag(
        self,
        pack_id: str,
        tag: str,
        *,
        expected_revision: str,
        idempotency_key: str | None = None,
    ) -> None:
        await self._transport.request(
            "DELETE",
            f"{_pack_path(pack_id)}/tags/{encode_path_segment(tag)}",
            params=[("expected_revision", expected_revision)],
            idempotency_key=idempotency_key,
            use_idempotency=True,
        )
