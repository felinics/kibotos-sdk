from __future__ import annotations

import hashlib
import socket

import httpx2
import pytest

from kibotos import KibotosError, PermissionDeniedError

from ..deployment import Deployment, skip
from ..services import GREETING, LARGE, SOCKET
from .tools import elsewhere, new_client


async def test_connect(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.services)
        async with workspace.connect(7) as connection:
            await connection.send("ping")
            assert await connection.recv() == b"ping"
        connection = await workspace.connect(9000)
        assert await connection.recv() == GREETING
        assert await connection.recv() == b""
        await connection.close()
        with pytest.raises(KibotosError):
            await workspace.connect(1)


async def test_connect_to_a_socket(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.services)
        with pytest.raises(PermissionDeniedError):
            await workspace.connect_socket("/run/other.sock")
        if shared.missing_socket is not None:
            skip(f"the workspace cannot have a socket of its own: {shared.missing_socket}")
        async with workspace.connect_socket(SOCKET) as connection:
            await connection.send(b"pong")
            await connection.close_write()
            assert b"".join([part async for part in connection]) == b"pong"


async def test_much_data(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.services)
        data = bytes(range(256)) * 4096
        async with workspace.connect(9001) as connection:
            await connection.send(data)
            await connection.close_write()
            answer = b"".join([part async for part in connection]).decode()
        assert answer == f"{len(data)} {hashlib.sha256(data).hexdigest()}\n"
        async with workspace.connect(9002) as connection:
            assert sum([len(part) async for part in connection]) == LARGE


async def test_forward_port(shared: Deployment) -> None:
    async with new_client() as client:
        workspace = client.workspaces.ref(shared.services)
        async with workspace.forward_port(8080) as tunnel:
            for _ in range(3):
                url = f"http://127.0.0.1:{tunnel.local_port}/"
                assert (await elsewhere(httpx2.get, url)).text == "hello from port 8080\n"
        tunnel = await workspace.forward_port(9001)

        def exchange() -> bytes:
            with socket.create_connection((tunnel.local_host, tunnel.local_port)) as local:
                local.sendall(b"abc")
                local.shutdown(socket.SHUT_WR)
                return local.recv(1000)

        assert (await elsewhere(exchange)).startswith(b"3 ba7816bf")
        await tunnel.close()
