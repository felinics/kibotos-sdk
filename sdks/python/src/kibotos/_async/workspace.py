"""The handle of a workspace."""

from __future__ import annotations

import os
from collections.abc import Mapping, Sequence
from datetime import datetime
from typing import Any, Literal

from .._convert import OMIT, Omit, given, model, nullable, optional, request_key
from .._gen.v1.api.workspaces import (
    delete_workspace,
    get_workspace,
    get_workspace_metrics,
    set_workspace_directories,
    set_workspace_network,
    set_workspace_packs,
    set_workspace_timeout,
    set_workspace_volumes,
    start_workspace,
    stop_workspace,
    update_workspace,
    wait_workspace,
)
from .._gen.v1.models.exposure import Exposure
from .._gen.v1.models.network_egress_rule import NetworkEgressRule
from .._gen.v1.models.network_mode import NetworkMode
from .._gen.v1.models.network_resolver_rule import NetworkResolverRule
from .._gen.v1.models.set_workspace_directories_request import SetWorkspaceDirectoriesRequest
from .._gen.v1.models.set_workspace_packs_request import SetWorkspacePacksRequest
from .._gen.v1.models.set_workspace_volumes_request import SetWorkspaceVolumesRequest
from .._gen.v1.models.start_workspace_request import StartWorkspaceRequest
from .._gen.v1.models.stop_workspace_request import StopWorkspaceRequest
from .._gen.v1.models.update_workspace_request import UpdateWorkspaceRequest
from .._gen.v1.models.update_workspace_request_labels_type_0 import (
    UpdateWorkspaceRequestLabelsType0,
)
from .._gen.v1.models.workspace import Workspace as WorkspaceData
from .._gen.v1.models.workspace_metrics import WorkspaceMetrics
from .._gen.v1.models.workspace_network_input import WorkspaceNetworkInput
from .._gen.v1.models.workspace_resources_input import WorkspaceResourcesInput
from .._gen.v1.models.workspace_status import WorkspaceStatus
from .._gen.v1.models.workspace_timeout_input import WorkspaceTimeoutInput
from .._gen.v1.models.workspace_volume_input import WorkspaceVolumeInput
from .._process import DEFAULT_MAX_OUTPUT, Argv, ProcessResult, PtySize, start_request, to_bytes
from .._session import port_target, socket_target
from .._wait import DEFAULT_WAIT, Wait
from .._workspace import (
    PackInput,
    TimeoutInput,
    VolumeInput,
    WorkspaceFields,
    pack_inputs,
    volume_inputs,
    with_volume,
    without_volume,
)
from ..errors import CommandError
from . import process as processes
from ._io import Opening
from .desktop import AsyncDesktop
from .files import AsyncFiles
from .http import AsyncHTTP
from .process import AsyncProcess
from .resources.exposures import AsyncExposures
from .service import AsyncConnection, AsyncTunnel, connect, forward
from .session import AsyncDataPlane
from .wait import wait_for


class AsyncWorkspace(WorkspaceFields):
    """A workspace: its data, and everything you can do with it.

    ``client.workspaces`` returns it. Methods that change the workspace also update the data.
    """

    def __init__(self, http: AsyncHTTP, id: str, data: WorkspaceData | None = None) -> None:
        super().__init__(id, data)
        self._http = http
        self._plane = AsyncDataPlane(http, id)
        self.files = AsyncFiles(self._plane)
        """Reads, writes, copies and watches files."""
        self.desktop = AsyncDesktop(self._plane)
        """Sees and controls the screen, in a workspace that has one."""

    # The workspace itself

    async def refresh(self) -> None:
        """Gets the current data."""
        self._data = await self._http.call(
            get_workspace._get_kwargs(self.id), get_workspace._parse_response
        )

    async def wait(
        self,
        status: WorkspaceStatus | str | Sequence[WorkspaceStatus | str] = "available",
        *,
        timeout: float = DEFAULT_WAIT,
    ) -> None:
        """Waits until the workspace has the status, or one of several.

        Raises ``WaitTimeoutError`` after ``timeout`` seconds, and ``UnexpectedStatusError`` when
        the workspace cannot reach the status any more, for example because it failed.
        """
        wait = Wait(self._http.config, "workspace", self.id, status, timeout)
        self._data = await wait_for(
            self._http,
            wait,
            lambda seconds: wait_workspace._get_kwargs(
                self.id, status=wait.statuses, timeout=seconds
            ),
            wait_workspace._parse_response,
        )

    async def start(
        self,
        *,
        timeout: TimeoutInput | None = None,
        wait: bool = True,
        wait_timeout: float = DEFAULT_WAIT,
        idempotency_key: str | None = None,
    ) -> None:
        """Starts a workspace that is stopped or failed, and waits until it can be used.

        ``timeout`` says when it expires, as for ``workspaces.create``.
        """
        self._data = await self._http.call(
            start_workspace._get_kwargs(
                self.id,
                body=StartWorkspaceRequest(timeout=optional(WorkspaceTimeoutInput, timeout)),
                idempotency_key=request_key(idempotency_key),
            ),
            start_workspace._parse_response,
        )
        self._plane.forget()
        if wait:
            await self.wait("available", timeout=wait_timeout)

    async def stop(
        self,
        *,
        force: bool = False,
        wait: bool = True,
        wait_timeout: float = DEFAULT_WAIT,
        idempotency_key: str | None = None,
    ) -> None:
        """Stops the workspace, and waits until it has stopped.

        Files and volumes are kept, processes are not. ``force`` does not let programs finish, and
        what they wrote last may be lost.
        """
        self._data = await self._http.call(
            stop_workspace._get_kwargs(
                self.id,
                body=StopWorkspaceRequest(force=force or None),
                idempotency_key=request_key(idempotency_key),
            ),
            stop_workspace._parse_response,
        )
        self._plane.forget()
        if wait:
            await self.wait("stopped", timeout=wait_timeout)

    async def delete(self) -> None:
        """Deletes the workspace. It takes a while, which this does not wait for."""
        self._data = await self._http.call(
            delete_workspace._get_kwargs(self.id), delete_workspace._parse_response
        )
        self._plane.forget()

    async def update(
        self,
        *,
        name: str | Omit | None = OMIT,
        labels: Mapping[str, str | None] | None = None,
        resources: WorkspaceResourcesInput | Mapping[str, Any] | None = None,
    ) -> None:
        """Changes the name, which None removes, and the given labels. None deletes a label.

        ``resources`` can change while the workspace is stopped. The disk can only grow.
        """
        body = UpdateWorkspaceRequest(
            name=nullable(name),
            labels=optional(UpdateWorkspaceRequestLabelsType0, labels),
            resources=optional(WorkspaceResourcesInput, resources),
        )
        self._data = await self._http.call(
            update_workspace._get_kwargs(self.id, body=body), update_workspace._parse_response
        )

    async def set_timeout(
        self,
        seconds: int,
        action: Literal["stop", "delete"] | str | None = None,
        *,
        idempotency_key: str | None = None,
    ) -> None:
        """Lets the workspace expire in a number of seconds from now. 0 turns that off."""
        self._data = await self._http.call(
            set_workspace_timeout._get_kwargs(
                self.id,
                body=WorkspaceTimeoutInput(seconds=seconds, action=action),
                idempotency_key=request_key(idempotency_key),
            ),
            set_workspace_timeout._parse_response,
        )

    async def set_network(
        self,
        mode: NetworkMode | str,
        *,
        allow: Sequence[str] | None = None,
        deny: Sequence[str] | None = None,
        egresses: Sequence[NetworkEgressRule | Mapping[str, Any]] | None = None,
        resolvers: Sequence[NetworkResolverRule | Mapping[str, Any]] | None = None,
        expected_revision: int | None = None,
        idempotency_key: str | None = None,
    ) -> None:
        """Replaces the policy for outbound traffic.

        With ``expected_revision``, taken from ``workspace.network.revision``, a policy that
        someone else has changed since is not overwritten.
        """
        body = WorkspaceNetworkInput(
            mode=mode,
            allow=list(allow) if allow is not None else None,
            deny=list(deny) if deny is not None else None,
            egresses=[model(NetworkEgressRule, rule) for rule in egresses]
            if egresses is not None
            else None,
            resolvers=[model(NetworkResolverRule, rule) for rule in resolvers]
            if resolvers is not None
            else None,
            expected_revision=expected_revision,
        )
        self._data = await self._http.call(
            set_workspace_network._get_kwargs(
                self.id, body=body, idempotency_key=request_key(idempotency_key)
            ),
            set_workspace_network._parse_response,
        )

    async def set_packs(self, packs: Sequence[PackInput]) -> None:
        """Replaces the Packs. The next start mounts them."""
        body = SetWorkspacePacksRequest(packs=pack_inputs(packs))
        self._data = await self._http.call(
            set_workspace_packs._get_kwargs(self.id, body=body),
            set_workspace_packs._parse_response,
        )

    async def set_volumes(self, volumes: Sequence[VolumeInput]) -> None:
        """Replaces all volumes of a workspace that is not running."""
        body = SetWorkspaceVolumesRequest(volumes=volume_inputs(volumes))
        self._data = await self._http.call(
            set_workspace_volumes._get_kwargs(self.id, body=body),
            set_workspace_volumes._parse_response,
        )

    async def attach_volume(
        self,
        volume_id: str,
        *,
        mount_path: str | None = None,
        delete_with_workspace: bool | None = None,
    ) -> None:
        """Attaches a volume to a workspace that is not running. The other volumes stay.

        For a volume that is attached already this replaces its mount path and options.
        """
        volume = WorkspaceVolumeInput(
            id=volume_id, mount_path=mount_path, delete_with_workspace=delete_with_workspace
        )
        await self.refresh()
        await self.set_volumes(with_volume(self.volumes, volume))

    async def detach_volume(self, volume_id: str) -> None:
        """Detaches a volume from a workspace that is not running. The other volumes stay.

        Raises ``NotFoundError`` when the volume is not attached to the workspace.
        """
        await self.refresh()
        await self.set_volumes(without_volume(self.volumes, volume_id, self.id))

    async def set_directories(
        self,
        directories: Sequence[str],
        *,
        expected_revision: int | None = None,
        idempotency_key: str | None = None,
    ) -> None:
        """Replaces the paths that the next start mounts from the writable layer.

        ``expected_revision`` is ``workspace.directories_revision`` unless you pass another one.
        Raises ``ConflictError`` when the list has been changed since.
        """
        if isinstance(directories, str):
            raise TypeError("directories is a list")
        if expected_revision is None:
            if self._data is None:
                await self.refresh()
            expected_revision = self.directories_revision
        body = SetWorkspaceDirectoriesRequest(
            directories=list(directories), expected_directories_revision=expected_revision
        )
        self._data = await self._http.call(
            set_workspace_directories._get_kwargs(
                self.id, body=body, idempotency_key=request_key(idempotency_key)
            ),
            set_workspace_directories._parse_response,
        )

    async def metrics(
        self, *, start: datetime | None = None, end: datetime | None = None
    ) -> WorkspaceMetrics:
        """The use of CPU, memory, disk and network over time."""
        return await self._http.call(
            get_workspace_metrics._get_kwargs(self.id, start=given(start), end=given(end)),
            get_workspace_metrics._parse_response,
        )

    async def expose(
        self,
        port: int,
        *,
        ttl_seconds: int | None = None,
        idempotency_key: str | None = None,
    ) -> Exposure:
        """Makes a port reachable at a public HTTPS URL."""
        return await AsyncExposures(self._http).create(
            self.id, port, ttl_seconds=ttl_seconds, idempotency_key=idempotency_key
        )

    async def exposures(self, *, include_revoked: bool = False) -> list[Exposure]:
        """All public URLs of the workspace. ``client.exposures`` can revoke them."""
        items = AsyncExposures(self._http).iterate(self.id, include_revoked=include_revoked or None)
        return [exposure async for exposure in items]

    # Processes

    async def exec(
        self,
        argv: Argv,
        *,
        cwd: str | os.PathLike[str] | None = None,
        env: Mapping[str, str] | None = None,
        user: str | None = None,
        timeout: float | None = None,
        stdin: bytes | str | None = None,
        max_output: int = DEFAULT_MAX_OUTPUT,
        check: bool = False,
    ) -> ProcessResult:
        """Runs a command to its end and returns its output.

        ``argv`` is a list and not run by a shell; use ``["sh", "-c", "..."]`` for shell syntax. An
        exit code other than 0 is not an error, except with ``check=True``, which raises
        ``CommandError``. ``cwd`` may be relative to the home directory of the user. A command that runs for more than ``timeout`` seconds is ended, and the
        result says ``timed_out``. Output beyond ``max_output`` bytes is dropped.
        """
        request = start_request(
            argv,
            cwd=cwd,
            env=env,
            user=user,
            timeout=timeout,
            pty=None,
            stdin=stdin is not None,
        )
        result = await processes.run(
            self._plane,
            request,
            stdin=to_bytes(stdin) if stdin is not None else None,
            max_output=max_output,
        )
        if check and result.exit_code != 0:
            raise CommandError(list(argv), result)
        return result

    async def spawn(
        self,
        argv: Argv,
        *,
        cwd: str | os.PathLike[str] | None = None,
        env: Mapping[str, str] | None = None,
        user: str | None = None,
        timeout: float | None = None,
        stdin: bool = False,
        pty: PtySize | Mapping[str, int] | None = None,
    ) -> AsyncProcess:
        """Starts a process and returns while it runs.

        ``stdin=True`` lets you send input. ``pty={"rows": 24, "columns": 80}`` gives the process a
        terminal, which has input, too.
        """
        request = start_request(
            argv, cwd=cwd, env=env, user=user, timeout=timeout, pty=pty, stdin=stdin
        )
        return await processes.spawn(self._plane, request)

    async def attach(
        self, process: str | int, *, resume: Mapping[str, int] | None = None
    ) -> AsyncProcess:
        """Listens to a process that is already running, or has ended recently.

        ``process`` is the ``id`` of a process, or its PID. The output begins with what comes next.
        To continue where another listener stopped, pass its ``offsets`` as ``resume``;
        ``{"stdout": 0, "stderr": 0}`` begins with the oldest output that is still kept.

        A process has one listener. The one before gets a ``ConflictError``.
        """
        return await processes.attach(self._plane, process, resume)

    # Ports and sockets

    def forward_port(
        self,
        port: int,
        local_port: int = 0,
        *,
        host: str = "127.0.0.1",
        family: Literal["ipv4", "ipv6"] = "ipv4",
    ) -> Opening[AsyncTunnel, object]:
        """Makes a port of the workspace reachable on this computer.

        The local port is a free one unless you choose it; see ``local_port`` of the result.
        ``family`` is the loopback address the service in the workspace listens on.
        """
        return forward(self._plane, port_target(port, family), host, local_port)

    def connect(
        self, port: int, *, family: Literal["ipv4", "ipv6"] = "ipv4"
    ) -> Opening[AsyncConnection, bytes]:
        """Opens a connection to a TCP port of the workspace."""
        return connect(self._plane, port_target(port, family))

    def connect_socket(self, path: str) -> Opening[AsyncConnection, bytes]:
        """Opens a connection to a Unix socket of the workspace.

        The platform only connects to sockets below ``/run/kibotos/services`` that belong to
        ``root:root`` and have the mode ``0600``. Others are refused with a PermissionDeniedError.
        Let programs of your own listen on a TCP port instead, and use ``connect``.
        """
        return connect(self._plane, socket_target(path))
