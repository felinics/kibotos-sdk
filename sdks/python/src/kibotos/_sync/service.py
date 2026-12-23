"""Connections to ports and sockets of a workspace, on top of the implementation for asyncio."""

from __future__ import annotations

import asyncio
from collections.abc import Iterator
from typing import Self

from .._service import AsyncConnection, AsyncTunnel, open_connection, portal
from .._session import Target
from .session import DataPlane


class Connection:
    """A stream of bytes to a port or socket in a workspace. Iterate over it to receive."""

    def __init__(self, inner: AsyncConnection) -> None:
        self._inner = inner

    def recv(self) -> bytes:
        """The next bytes, as many as have arrived together. Empty when the other side is done."""
        return portal.run(self._inner.recv())

    def send(self, data: bytes | str) -> None:
        """Sends all of the bytes."""
        portal.run(self._inner.send(data))

    def close_write(self) -> None:
        """Tells the other side that nothing more follows. Receiving goes on."""
        portal.run(self._inner.close_write())

    def close(self) -> None:
        """Ends the connection in both directions."""
        portal.run(self._inner.close())

    def __iter__(self) -> Iterator[bytes]:
        while data := self.recv():
            yield data

    def __enter__(self) -> Self:
        return self

    def __exit__(self, *_: object) -> None:
        self.close()


class Tunnel:
    """A port on this computer that leads to one in a workspace."""

    def __init__(self, inner: AsyncTunnel) -> None:
        self._inner = inner

    @property
    def local_host(self) -> str:
        return self._inner.local_host

    @property
    def local_port(self) -> int:
        return self._inner.local_port

    def close(self) -> None:
        """Stops listening and ends the connections."""
        portal.run(self._inner.close())

    def __enter__(self) -> Self:
        return self

    def __exit__(self, *_: object) -> None:
        self.close()


def _connect(plane: DataPlane, target: Target) -> AsyncConnection:
    return plane.attempt(
        lambda session: portal.run(open_connection(session, target)), repeat=True, target=target
    )


def connect(plane: DataPlane, target: Target) -> Connection:
    return Connection(_connect(plane, target))


def forward(plane: DataPlane, target: Target, host: str, port: int) -> Tunnel:
    # A workspace that cannot be reached should be an error here and not of the first connection.
    plane.session(target)

    async def dial() -> AsyncConnection:
        return await asyncio.to_thread(_connect, plane, target)

    async def open() -> AsyncTunnel:
        return await AsyncTunnel(dial)._open(host, port)

    return Tunnel(portal.run(open()))


__all__ = ["Connection", "Tunnel", "connect", "forward"]
