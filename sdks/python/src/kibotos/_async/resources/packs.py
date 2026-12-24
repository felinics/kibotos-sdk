from __future__ import annotations

import os
from collections.abc import Callable, Mapping, Sequence
from typing import Any

from ..._convert import given, request_key
from ..._files import AsyncSource
from ..._gen.v1.api.packs import (
    create_pack,
    create_pack_revision,
    delete_pack,
    delete_pack_revision,
    delete_pack_tag,
    get_pack,
    get_pack_revision,
    list_packs,
    set_pack_tag,
)
from ..._gen.v1.models.build import Build
from ..._gen.v1.models.build_registry_login_input import BuildRegistryLoginInput
from ..._gen.v1.models.create_pack_request import CreatePackRequest
from ..._gen.v1.models.create_pack_revision_request import CreatePackRevisionRequest
from ..._gen.v1.models.pack import Pack
from ..._gen.v1.models.pack_revision import PackRevision
from ..._gen.v1.models.pack_tag import PackTag
from ..._gen.v1.models.set_pack_tag_request import SetPackTagRequest
from ..._gen.v1.models.workspace_resources_input import WorkspaceResourcesInput
from ..._pages import Page
from ..http import AsyncHTTP
from ..pages import AsyncItems
from .builds import DEFAULT_BUILD_WAIT, AsyncBuilds


class AsyncPacks:
    """Tools that are mounted into workspaces: ``client.packs``."""

    def __init__(self, http: AsyncHTTP, builds: AsyncBuilds) -> None:
        self._http = http
        self._builds = builds

    async def build(
        self,
        directory: str | os.PathLike[str] | None = None,
        *,
        image: str | None = None,
        archive: AsyncSource | None = None,
        display_name: str | None = None,
        description: str | None = None,
        revision_of: str | None = None,
        tags: Sequence[str] | None = None,
        zone: str | None = None,
        containerfile: str | None = None,
        target: str | None = None,
        build_args: Mapping[str, str] | None = None,
        secrets: Mapping[str, str] | None = None,
        registry_logins: Sequence[BuildRegistryLoginInput | Mapping[str, Any]] | None = None,
        builder_resources: WorkspaceResourcesInput | Mapping[str, Any] | None = None,
        on_build: Callable[[Build], object] | None = None,
        on_log: Callable[[str], object] | None = None,
        timeout: float = DEFAULT_BUILD_WAIT,
    ) -> PackRevision:
        """Builds a Pack from a directory with a Containerfile, or from an existing image.

        Pass one of ``directory``, ``image`` (its reference) and ``archive`` (a tar file as a path
        or stream). ``display_name`` and ``description`` are needed for a new Pack; with
        ``revision_of`` the build adds a revision to an existing one.

        What the ignore file of the directory names is not sent. That is the first that exists of
        ``<containerfile>.dockerignore``, ``.containerignore`` and ``.dockerignore``.

        ``on_build`` is called with the build when it was created: with its ``id`` you can follow or
        cancel it elsewhere. ``on_log`` is called with the text of the log as it is written.

        Returns the revision the build made; its ``pack_id`` is the Pack. A build that fails raises
        ``UnexpectedStatusError``. ``client.builds`` has the single steps.
        """
        result = await self._builds._run(
            "pack",
            directory=directory,
            archive=archive,
            image=image,
            containerfile=containerfile,
            target=target,
            build_args=build_args,
            on_build=on_build,
            on_log=on_log,
            timeout=timeout,
            display_name=display_name,
            description=description,
            revision_of=revision_of,
            tags=tags,
            zone=zone,
            secrets=secrets,
            registry_logins=registry_logins,
            builder_resources=builder_resources,
        )
        return await self.get_revision(result.id, result.revision)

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
        """Registers an image that is in the registry already. See ``build`` to make one."""
        body = CreatePackRequest(
            display_name=display_name,
            description=description,
            repository=repository,
            digest=digest,
            zone=zone,
            tags=list(tags) if tags is not None else None,
        )
        return await self._http.call(
            create_pack._get_kwargs(body=body, idempotency_key=request_key(idempotency_key)),
            create_pack._parse_response,
        )

    async def get(self, id: str) -> Pack:
        return await self._http.call(get_pack._get_kwargs(id), get_pack._parse_response)

    async def list(
        self,
        *,
        zone: str | None = None,
        limit: int | None = None,
        page_token: str | None = None,
    ) -> Page[Pack]:
        """Lists the Packs you can use, those of Kibotos and those of your organization."""
        page = await self._http.call(
            list_packs._get_kwargs(
                zone=given(zone), limit=given(limit), page_token=given(page_token)
            ),
            list_packs._parse_response,
        )
        return Page(page.data, page.next_page_token, page.unavailable_zones)

    def iterate(
        self,
        *,
        zone: str | None = None,
        page_size: int | None = None,
    ) -> AsyncItems[Pack]:
        """All Packs that match, page by page."""
        return AsyncItems(lambda token: self.list(zone=zone, limit=page_size, page_token=token))

    async def delete(self, id: str, *, idempotency_key: str | None = None) -> None:
        """Deletes a Pack of your organization. All of its revisions must be deleted first."""
        await self._http.call(
            delete_pack._get_kwargs(id, idempotency_key=request_key(idempotency_key)),
            delete_pack._parse_response,
        )

    async def create_revision(
        self,
        id: str,
        *,
        repository: str,
        digest: str,
        display_name: str | None = None,
        description: str | None = None,
        tags: Sequence[str] | None = None,
        idempotency_key: str | None = None,
    ) -> PackRevision:
        """Registers another image, to which the given tags move."""
        body = CreatePackRevisionRequest(
            repository=repository,
            digest=digest,
            display_name=display_name,
            description=description,
            tags=list(tags) if tags is not None else None,
        )
        return await self._http.call(
            create_pack_revision._get_kwargs(
                id, body=body, idempotency_key=request_key(idempotency_key)
            ),
            create_pack_revision._parse_response,
        )

    async def get_revision(self, id: str, revision_id: str) -> PackRevision:
        return await self._http.call(
            get_pack_revision._get_kwargs(id, revision_id), get_pack_revision._parse_response
        )

    async def delete_revision(
        self, id: str, revision_id: str, *, idempotency_key: str | None = None
    ) -> None:
        """Deletes a revision that no tag and no workspace refers to."""
        await self._http.call(
            delete_pack_revision._get_kwargs(
                id, revision_id, idempotency_key=request_key(idempotency_key)
            ),
            delete_pack_revision._parse_response,
        )

    async def set_tag(
        self,
        id: str,
        tag: str,
        *,
        revision: str,
        expected_revision: str | None = None,
        expect_absent: bool | None = None,
        idempotency_key: str | None = None,
    ) -> PackTag:
        """Points a tag at a revision.

        Pass the revision it points to now as ``expected_revision``, or ``expect_absent=True`` for
        a new tag. Raises ``ConflictError`` when that is not the case.
        """
        body = SetPackTagRequest(
            revision=revision, expected_revision=expected_revision, expect_absent=expect_absent
        )
        return await self._http.call(
            set_pack_tag._get_kwargs(
                id, tag, body=body, idempotency_key=request_key(idempotency_key)
            ),
            set_pack_tag._parse_response,
        )

    async def delete_tag(
        self, id: str, tag: str, *, expected_revision: str, idempotency_key: str | None = None
    ) -> None:
        """Removes a tag that points to ``expected_revision``."""
        await self._http.call(
            delete_pack_tag._get_kwargs(
                id,
                tag,
                expected_revision=expected_revision,
                idempotency_key=request_key(idempotency_key),
            ),
            delete_pack_tag._parse_response,
        )
