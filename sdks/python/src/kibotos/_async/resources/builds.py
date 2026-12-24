from __future__ import annotations

import contextlib
import os
from collections.abc import AsyncIterator, Callable, Mapping, Sequence
from typing import Any, Final, TypeVar

from ..._archive import directory_archive
from ..._convert import given, model, optional, request_key
from ..._files import AsyncSource, FileWriteResult
from ..._gen.v1.api.builds import (
    cancel_build,
    create_build,
    create_build_upload,
    get_build,
    get_build_logs,
    list_builds,
    start_build,
    wait_build,
)
from ..._gen.v1.models.build import Build
from ..._gen.v1.models.build_kind import BuildKind
from ..._gen.v1.models.build_logs import BuildLogs
from ..._gen.v1.models.build_registry_login_input import BuildRegistryLoginInput
from ..._gen.v1.models.build_result import BuildResult
from ..._gen.v1.models.build_source_build_args_input import BuildSourceBuildArgsInput
from ..._gen.v1.models.build_source_input import BuildSourceInput
from ..._gen.v1.models.build_status import BuildStatus
from ..._gen.v1.models.create_build_request import CreateBuildRequest
from ..._gen.v1.models.error_response import ErrorResponse
from ..._gen.v1.models.start_build_request import StartBuildRequest
from ..._gen.v1.models.start_build_request_secrets_type_0 import StartBuildRequestSecretsType0
from ..._gen.v1.models.workspace_resources_input import WorkspaceResourcesInput
from ..._pages import Page
from ..._retry import Deadline
from ..._session import Access, Target, upload_access
from ..._wait import EXTRA_SECONDS, Wait, ended_badly
from ...errors import KibotosError, WaitTimeoutError
from .._io import blocking, sleep
from ..http import AsyncHTTP
from ..pages import AsyncItems
from ..plane import AsyncPlane
from ..upload import AsyncUpload
from ..wait import wait_for

T = TypeVar("T")

DEFAULT_BUILD_WAIT: Final = 3600.0
_LOG_SECONDS: Final = 30
_FINAL: Final = ("succeeded", "failed", "canceled")


class AsyncBuilds:
    """Builds of templates and Packs: ``client.builds``.

    ``client.templates.build()`` and ``client.packs.build()`` do all of it in one call.
    """

    def __init__(self, http: AsyncHTTP) -> None:
        self._http = http

    async def create(
        self,
        kind: BuildKind | str,
        source: BuildSourceInput | Mapping[str, Any],
        *,
        display_name: str | None = None,
        description: str | None = None,
        revision_of: str | None = None,
        tags: Sequence[str] | None = None,
        zone: str | None = None,
        user: str | None = None,
        add_user: bool | None = None,
        shell: str | None = None,
        builder_resources: WorkspaceResourcesInput | Mapping[str, Any] | None = None,
        idempotency_key: str | None = None,
    ) -> Build:
        """Creates a build of a ``template`` or ``pack``.

        Call ``start`` next, and ``upload`` before it if the source is ``{"type": "archive"}``.
        """
        body = CreateBuildRequest(
            kind=kind,
            source=model(BuildSourceInput, source),
            display_name=display_name,
            description=description,
            revision_of=revision_of,
            tags=list(tags) if tags is not None else None,
            zone=zone,
            user=user,
            add_user=add_user,
            shell=shell,
            builder_resources=optional(WorkspaceResourcesInput, builder_resources),
        )
        return await self._http.call(
            create_build._get_kwargs(body=body, idempotency_key=request_key(idempotency_key)),
            create_build._parse_response,
        )

    async def get(self, id: str) -> Build:
        return await self._http.call(get_build._get_kwargs(id), get_build._parse_response)

    async def list(
        self,
        *,
        kind: BuildKind | None = None,
        status: BuildStatus | None = None,
        zone: str | None = None,
        limit: int | None = None,
        page_token: str | None = None,
    ) -> Page[Build]:
        """Lists builds zone by zone, the oldest first."""
        page = await self._http.call(
            list_builds._get_kwargs(
                kind=given(kind),
                status=given(status),
                zone=given(zone),
                limit=given(limit),
                page_token=given(page_token),
            ),
            list_builds._parse_response,
        )
        return Page(page.data, page.next_page_token, page.unavailable_zones)

    def iterate(
        self,
        *,
        kind: BuildKind | None = None,
        status: BuildStatus | None = None,
        zone: str | None = None,
        page_size: int | None = None,
    ) -> AsyncItems[Build]:
        """All builds that match, page by page."""
        return AsyncItems(
            lambda token: self.list(
                kind=kind, status=status, zone=zone, limit=page_size, page_token=token
            )
        )

    async def upload(
        self, id: str, archive: AsyncSource, *, timeout: float = 300
    ) -> FileWriteResult:
        """Sends the archive of a build from an archive.

        ``archive`` is the path of a directory or tar file, a file opened in binary mode, or an
        iterable of bytes. The build has to be ready for it, which this waits for up to ``timeout``
        seconds.
        """
        if isinstance(archive, (str, os.PathLike)) and await blocking(os.path.isdir, archive):
            archive = directory_archive(archive)
        return await AsyncUpload(_AsyncBuildPlane(self._http, id, timeout)).send(archive)

    async def start(
        self,
        id: str,
        *,
        secrets: Mapping[str, str] | None = None,
        registry_logins: Sequence[BuildRegistryLoginInput | Mapping[str, Any]] | None = None,
        timeout: float = 300,
        idempotency_key: str | None = None,
    ) -> Build:
        """Starts a build, after its archive was uploaded if it has one.

        The build has to be ready for it, which this waits for up to ``timeout`` seconds. The
        secrets are only for this build, and the log has a ``*`` for each of their characters. A
        build that was started before is returned as it is, with the secrets it has.
        """
        body = StartBuildRequest(
            secrets=optional(StartBuildRequestSecretsType0, secrets),
            registry_logins=[model(BuildRegistryLoginInput, login) for login in registry_logins]
            if registry_logins is not None
            else None,
        )
        return await _when_prepared(
            self._http,
            start_build._get_kwargs(id, body=body, idempotency_key=request_key(idempotency_key)),
            start_build._parse_response,
            timeout,
        )

    async def cancel(self, id: str, *, idempotency_key: str | None = None) -> Build:
        """Ends a build that is not finished."""
        return await self._http.call(
            cancel_build._get_kwargs(id, idempotency_key=request_key(idempotency_key)),
            cancel_build._parse_response,
        )

    async def wait(
        self,
        id: str,
        status: BuildStatus | str | Sequence[BuildStatus | str] = "succeeded",
        *,
        timeout: float = DEFAULT_BUILD_WAIT,
    ) -> Build:
        """Waits until the build has the status, or one of several.

        Raises ``UnexpectedStatusError`` when the build cannot reach the status any more, for
        example because it failed.
        """
        wait = Wait(self._http.config, "build", id, status, timeout)
        return await wait_for(
            self._http,
            wait,
            lambda seconds: wait_build._get_kwargs(id, status=wait.statuses, timeout=seconds),
            wait_build._parse_response,
        )

    async def logs(self, id: str, *, offset: int = 0, timeout: int = 0) -> BuildLogs:
        """The log from a position on. ``timeout`` is how long to wait for new text."""
        return await self._http.call(
            get_build_logs._get_kwargs(id, offset=offset, timeout=timeout),
            get_build_logs._parse_response,
            timeout=max(self._http.config.timeout, timeout + EXTRA_SECONDS),
        )

    async def follow_logs(self, id: str, *, offset: int = 0) -> AsyncIterator[str]:
        """The text of the log as it is written, until the build ends."""
        while True:
            part = await self.logs(id, offset=offset, timeout=_LOG_SECONDS)
            if part.data:
                yield part.data
            if part.complete:
                return
            offset = part.next_offset

    async def _run(
        self,
        kind: str,
        *,
        directory: str | os.PathLike[str] | None,
        archive: AsyncSource | None,
        image: str | None,
        containerfile: str | None,
        target: str | None,
        build_args: Mapping[str, str] | None,
        no_cache: bool | None,
        secrets: Mapping[str, str] | None,
        registry_logins: Sequence[BuildRegistryLoginInput | Mapping[str, Any]] | None,
        on_build: Callable[[Build], object] | None,
        on_log: Callable[[str], object] | None,
        timeout: float,
        **settings: Any,
    ) -> BuildResult:
        """Builds something from beginning to end."""
        if [directory, archive, image].count(None) != 2:
            raise ValueError("pass exactly one of directory, archive and image")
        if directory is not None:
            archive = directory_archive(directory, containerfile=containerfile)
        deadline = Deadline(timeout)
        build = await self.create(
            kind,
            BuildSourceInput(
                type_="image" if image is not None else "archive",
                image=image,
                containerfile=containerfile,
                target=target,
                build_args=optional(BuildSourceBuildArgsInput, build_args),
                no_cache=no_cache,
            ),
            **settings,
        )
        try:
            if on_build is not None:
                on_build(build)
            if archive is not None:
                await self.upload(build.id, archive, timeout=max(1.0, deadline.remaining))
            await self.start(
                build.id,
                secrets=secrets,
                registry_logins=registry_logins,
                timeout=max(1.0, deadline.remaining),
            )
            if on_log is not None:
                async for text in self.follow_logs(build.id):
                    on_log(text)
                    if deadline.remaining <= 0:
                        break
            build = await self.wait(build.id, _FINAL, timeout=max(1.0, deadline.remaining))
        except BaseException as error:
            if isinstance(error, KibotosError):
                # A step is refused when the build has ended. Why it did says more than that.
                with contextlib.suppress(KibotosError):
                    build = await self.get(build.id)
                if build.status in ("failed", "canceled"):
                    raise ended_badly("build", build.to_dict()) from error
            # A build that nobody waits for would go on and publish something.
            with contextlib.suppress(KibotosError):
                await self.cancel(build.id)
            raise
        if build.result is None:
            raise ended_badly("build", build.to_dict())
        return build.result


class _AsyncBuildPlane(AsyncPlane):
    """The way to the place where the archive of a build goes."""

    def __init__(self, http: AsyncHTTP, id: str, timeout: float) -> None:
        super().__init__(http)
        self._id = id
        self._timeout = timeout

    async def _create(self, target: Target | None, renewed: Access | None) -> Access:
        upload = await _when_prepared(
            self.http,
            create_build_upload._get_kwargs(self._id, idempotency_key=request_key(None)),
            create_build_upload._parse_response,
            self._timeout,
        )
        return upload_access(upload, insecure=self.insecure)


async def _when_prepared(
    http: AsyncHTTP,
    request: dict[str, Any],
    parse: Callable[..., T | ErrorResponse | None],
    timeout: float,
) -> T:
    """Repeats a request until the workspace of the build is ready for it."""
    deadline = Deadline(timeout)
    while True:
        try:
            # The API waits up to 30 seconds before it answers.
            return await http.call(
                request, parse, timeout=max(http.config.timeout, 30 + EXTRA_SECONDS)
            )
        except WaitTimeoutError:
            if deadline.remaining <= 0:
                raise
            await sleep(0.5)
