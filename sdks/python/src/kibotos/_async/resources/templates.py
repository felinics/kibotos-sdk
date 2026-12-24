from __future__ import annotations

import os
from collections.abc import Callable, Mapping, Sequence
from typing import Any

from ..._convert import given, request_key
from ..._files import AsyncSource
from ..._gen.v1.api.templates import (
    create_template,
    create_template_revision,
    delete_template,
    delete_template_revision,
    delete_template_tag,
    get_template,
    get_template_revision,
    list_template_revisions,
    list_templates,
    set_template_tag,
)
from ..._gen.v1.models.build import Build
from ..._gen.v1.models.build_registry_login_input import BuildRegistryLoginInput
from ..._gen.v1.models.catalog_owner import CatalogOwner
from ..._gen.v1.models.create_template_request import CreateTemplateRequest
from ..._gen.v1.models.create_template_revision_request import CreateTemplateRevisionRequest
from ..._gen.v1.models.set_template_tag_request import SetTemplateTagRequest
from ..._gen.v1.models.template import Template
from ..._gen.v1.models.template_revision import TemplateRevision
from ..._gen.v1.models.template_tag import TemplateTag
from ..._gen.v1.models.template_with_revision import TemplateWithRevision
from ..._gen.v1.models.workspace_resources_input import WorkspaceResourcesInput
from ..._pages import Page
from ..http import AsyncHTTP
from ..pages import AsyncItems
from .builds import DEFAULT_BUILD_WAIT, AsyncBuilds


class AsyncTemplates:
    """What workspaces start from: ``client.templates``."""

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
        user: str | None = None,
        shell: str | None = None,
        containerfile: str | None = None,
        target: str | None = None,
        build_args: Mapping[str, str] | None = None,
        secrets: Mapping[str, str] | None = None,
        registry_logins: Sequence[BuildRegistryLoginInput | Mapping[str, Any]] | None = None,
        builder_resources: WorkspaceResourcesInput | Mapping[str, Any] | None = None,
        on_build: Callable[[Build], object] | None = None,
        on_log: Callable[[str], object] | None = None,
        timeout: float = DEFAULT_BUILD_WAIT,
    ) -> TemplateWithRevision:
        """Builds a template from a directory with a Containerfile, or from an existing image.

        Pass one of ``directory``, ``image`` (its reference) and ``archive`` (a tar file as a path
        or stream). ``display_name`` and ``description`` are needed for a new template; with
        ``revision_of`` the build adds a revision to an existing one.

        What the ignore file of the directory names is not sent. That is the first that exists of
        ``<containerfile>.dockerignore``, ``.containerignore`` and ``.dockerignore``.

        ``on_build`` is called with the build when it was created: with its ``id`` you can follow or
        cancel it elsewhere. ``on_log`` is called with the text of the log as it is written.

        Returns the template with the revision the build made. A build that fails raises
        ``UnexpectedStatusError``. ``client.builds`` has the single steps.
        """
        result = await self._builds._run(
            "template",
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
            user=user,
            shell=shell,
            secrets=secrets,
            registry_logins=registry_logins,
            builder_resources=builder_resources,
        )
        template = await self.get(result.id)
        revision = await self.get_revision(result.id, result.revision)
        return TemplateWithRevision.from_dict(
            {**template.to_dict(), "revision": revision.to_dict()}
        )

    async def create(
        self,
        *,
        display_name: str,
        description: str,
        repository: str,
        digest: str,
        zone: str | None = None,
        tags: Sequence[str] | None = None,
        shell: str | None = None,
        user: str | None = None,
        idempotency_key: str | None = None,
    ) -> TemplateWithRevision:
        """Registers an image that is in the registry already. See ``build`` to make one."""
        body = CreateTemplateRequest(
            display_name=display_name,
            description=description,
            repository=repository,
            digest=digest,
            zone=zone,
            tags=list(tags) if tags is not None else None,
            shell=shell,
            user=user,
        )
        return await self._http.call(
            create_template._get_kwargs(body=body, idempotency_key=request_key(idempotency_key)),
            create_template._parse_response,
        )

    async def get(self, id: str) -> Template:
        return await self._http.call(get_template._get_kwargs(id), get_template._parse_response)

    async def list(
        self,
        *,
        owner: CatalogOwner | None = None,
        zone: str | None = None,
        limit: int | None = None,
        page_token: str | None = None,
    ) -> Page[Template]:
        """Lists the templates you can use, those of Kibotos and those of your organization."""
        page = await self._http.call(
            list_templates._get_kwargs(
                owner=given(owner),
                zone=given(zone),
                limit=given(limit),
                page_token=given(page_token),
            ),
            list_templates._parse_response,
        )
        return Page(page.data, page.next_page_token, page.unavailable_zones)

    def iterate(
        self,
        *,
        owner: CatalogOwner | None = None,
        zone: str | None = None,
        page_size: int | None = None,
    ) -> AsyncItems[Template]:
        """All templates that match, page by page."""
        return AsyncItems(
            lambda token: self.list(owner=owner, zone=zone, limit=page_size, page_token=token)
        )

    async def delete(self, id: str, *, idempotency_key: str | None = None) -> None:
        """Deletes a template of your organization. All of its revisions must be deleted first."""
        await self._http.call(
            delete_template._get_kwargs(id, idempotency_key=request_key(idempotency_key)),
            delete_template._parse_response,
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
        shell: str | None = None,
        user: str | None = None,
        idempotency_key: str | None = None,
    ) -> TemplateRevision:
        """Registers another image, to which the given tags move."""
        body = CreateTemplateRevisionRequest(
            repository=repository,
            digest=digest,
            display_name=display_name,
            description=description,
            tags=list(tags) if tags is not None else None,
            shell=shell,
            user=user,
        )
        return await self._http.call(
            create_template_revision._get_kwargs(
                id, body=body, idempotency_key=request_key(idempotency_key)
            ),
            create_template_revision._parse_response,
        )

    async def get_revision(self, id: str, revision_id: str) -> TemplateRevision:
        return await self._http.call(
            get_template_revision._get_kwargs(id, revision_id),
            get_template_revision._parse_response,
        )

    async def delete_revision(
        self, id: str, revision_id: str, *, idempotency_key: str | None = None
    ) -> None:
        """Deletes a revision that no tag and no workspace refers to."""
        await self._http.call(
            delete_template_revision._get_kwargs(
                id, revision_id, idempotency_key=request_key(idempotency_key)
            ),
            delete_template_revision._parse_response,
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
    ) -> TemplateTag:
        """Points a tag at a revision.

        Pass the revision it points to now as ``expected_revision``, or ``expect_absent=True`` for
        a new tag. Raises ``ConflictError`` when that is not the case.
        """
        body = SetTemplateTagRequest(
            revision=revision, expected_revision=expected_revision, expect_absent=expect_absent
        )
        return await self._http.call(
            set_template_tag._get_kwargs(
                id, tag, body=body, idempotency_key=request_key(idempotency_key)
            ),
            set_template_tag._parse_response,
        )

    async def delete_tag(
        self, id: str, tag: str, *, expected_revision: str, idempotency_key: str | None = None
    ) -> None:
        """Removes a tag that points to ``expected_revision``."""
        await self._http.call(
            delete_template_tag._get_kwargs(
                id,
                tag,
                expected_revision=expected_revision,
                idempotency_key=request_key(idempotency_key),
            ),
            delete_template_tag._parse_response,
        )

    async def list_revisions(
        self, id: str, *, limit: int | None = None, page_token: str | None = None
    ) -> Page[TemplateRevision]:
        """Lists the revisions of a template."""
        page = await self._http.call(
            list_template_revisions._get_kwargs(
                id, limit=given(limit), page_token=given(page_token)
            ),
            list_template_revisions._parse_response,
        )
        return Page(page.data, page.next_page_token)

    def iterate_revisions(
        self, id: str, *, page_size: int | None = None
    ) -> AsyncItems[TemplateRevision]:
        """All revisions of a template, page by page."""
        return AsyncItems(lambda token: self.list_revisions(id, limit=page_size, page_token=token))
