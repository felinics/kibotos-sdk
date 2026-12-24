"""What can be done in a workspace, and the session it is done with."""

from __future__ import annotations

import os
from collections.abc import Mapping
from typing import Any, Literal

import httpx2

from .._failures import file_error, rpc_error_response
from .._gen import rpc
from .._process import DEFAULT_MAX_OUTPUT, Argv, ProcessResult, PtySize, start_request, to_bytes
from .._session import SessionCredential, port_target, refused, socket_target
from ..errors import CommandError
from . import process as processes
from ._io import Opening
from .desktop import AsyncDesktop
from .files import AsyncFiles
from .plane import AsyncDataPlane, AsyncRPC
from .process import AsyncProcess
from .service import AsyncConnection, AsyncTunnel, connect, forward


class AsyncSessionMethods:
    """What a session and its workspace have in common: these methods are the same for both."""

    _plane: AsyncDataPlane

    files: AsyncFiles
    """Reads, writes, copies and watches files."""
    desktop: AsyncDesktop
    """Sees and controls the screen, in a workspace that has one."""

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


class AsyncSession(AsyncSessionMethods):
    """Access to a workspace that is running.

    ``workspace.session`` is the one the methods of the workspace use. It goes on with the next
    execution when the workspace is restarted. ``workspace.open_session()`` returns another one,
    which ends with the execution: after a restart its methods raise a ``ConflictError`` with the
    code ``workspace_restarted``.

    Both get a new credential before the old one expires, and when the workspace refuses it.
    """

    def __init__(self, plane: AsyncDataPlane) -> None:
        self._plane = plane
        self.files = AsyncFiles(plane)
        self.desktop = AsyncDesktop(plane)
        carrier = AsyncRPC(plane, repeat=False)
        self.process_service = rpc.AsyncProcessServiceClient(carrier)
        """The generated client behind ``exec``, ``spawn`` and ``attach``. See ``kibotos.rpc``."""
        self.filesystem_service = rpc.AsyncFilesystemServiceClient(carrier)
        """The generated client behind ``files``."""
        self.desktop_service = rpc.AsyncDesktopServiceClient(carrier)
        """The generated client behind ``desktop``."""

    def __repr__(self) -> str:
        return f"<{type(self).__name__} workspace_id={self.workspace_id!r}>"

    @property
    def workspace_id(self) -> str:
        return self._plane.workspace_id

    async def credential(
        self,
        *,
        port: int | None = None,
        family: Literal["ipv4", "ipv6"] = "ipv4",
        socket: str | None = None,
    ) -> SessionCredential:
        """The current credential, after a renewal if it is due.

        To connect to a port or socket yourself, name it: only that credential allows it.
        """
        if port is not None and socket is not None:
            raise ValueError("pass a port or a socket, not both")
        if port is not None:
            return await self._plane.credential(port_target(port, family))
        return await self._plane.credential(socket_target(socket) if socket is not None else None)

    async def renew(self) -> SessionCredential:
        """Replaces the credential now. The old one stays valid until it expires."""
        return await self._plane.renew()

    async def request(
        self,
        method: str,
        path: str,
        *,
        params: Mapping[str, Any] | None = None,
        headers: Mapping[str, str] | None = None,
        json: Any = None,
        content: bytes | None = None,
        timeout: float | None = None,
    ) -> httpx2.Response:
        """Sends a request of your own to the workspace, with the credential.

        ``path`` begins with ``/`` and is one of the endpoint in ``credential()``. The response is
        returned whatever its status is, also a redirect, which is not followed.
        """
        if not path.startswith("/"):
            raise ValueError(f"path must begin with /, got {path!r}")
        http = self._plane.http

        async def send(access: SessionCredential) -> httpx2.Response:
            response = await http.open(
                method,
                access.endpoint + path,
                credential=access.credential,
                params=params,
                headers=headers,
                json=json,
                content=content,
                timeout=timeout,
            )
            body = await http.read(response, timeout)
            if not response.is_success:
                # The file API and the RPCs of a workspace write their errors differently.
                for failure in (file_error, rpc_error_response):
                    error = failure(response.status_code, response.headers, body)
                    if refused(error):
                        raise error
            return response

        return await self._plane.attempt(send, repeat=method.upper() in ("GET", "HEAD"))
