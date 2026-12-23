"""Connections to ports and sockets of a workspace. ``kibotos._sync.service`` is the counterpart."""

from __future__ import annotations

from .._service import AsyncConnection, AsyncTunnel, open_connection
from .._session import Target
from ._io import Opening
from .session import AsyncDataPlane


async def _connect(plane: AsyncDataPlane, target: Target) -> AsyncConnection:
    return await plane.attempt(
        lambda session: open_connection(session, target), repeat=True, target=target
    )


async def _forward(plane: AsyncDataPlane, target: Target, host: str, port: int) -> AsyncTunnel:
    # A workspace that cannot be reached should be an error here and not of the first connection.
    await plane.session(target)
    return await AsyncTunnel(lambda: _connect(plane, target))._open(host, port)


def connect(plane: AsyncDataPlane, target: Target) -> Opening[AsyncConnection, bytes]:
    return Opening(_connect(plane, target))


def forward(
    plane: AsyncDataPlane, target: Target, host: str, port: int
) -> Opening[AsyncTunnel, object]:
    return Opening(_forward(plane, target, host, port))


__all__ = ["AsyncConnection", "AsyncTunnel", "connect", "forward"]
