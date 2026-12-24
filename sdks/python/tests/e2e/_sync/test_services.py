# Written by scripts/sync.py from _async/test_services.py. DO NOT EDIT.
from __future__ import annotations

import hashlib
import socket

import httpx2
import pytest

from kibotos import KibotosError, PermissionDeniedError

from ..deployment import Deployment, skip
from ..services import GREETING, LARGE, SOCKET
from .tools import elsewhere, new_client


def test_connect(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.services)
        with workspace.connect(7) as connection:
            connection.send("ping")
            assert connection.recv() == b"ping"
        connection = workspace.connect(9000)
        assert connection.recv() == GREETING
        assert connection.recv() == b""
        connection.close()
        with pytest.raises(KibotosError):
            workspace.connect(1)


def test_connect_to_a_socket(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.services)
        with pytest.raises(PermissionDeniedError):
            workspace.connect_socket("/run/other.sock")
        if shared.missing_socket is not None:
            skip(f"the workspace cannot have a socket of its own: {shared.missing_socket}")
        with workspace.connect_socket(SOCKET) as connection:
            connection.send(b"pong")
            connection.close_write()
            assert b"".join([part for part in connection]) == b"pong"


def test_much_data(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.services)
        data = bytes(range(256)) * 4096
        with workspace.connect(9001) as connection:
            connection.send(data)
            connection.close_write()
            answer = b"".join([part for part in connection]).decode()
        assert answer == f"{len(data)} {hashlib.sha256(data).hexdigest()}\n"
        with workspace.connect(9002) as connection:
            assert sum([len(part) for part in connection]) == LARGE


def test_forward_port(shared: Deployment) -> None:
    with new_client() as client:
        workspace = client.workspaces.ref(shared.services)
        with workspace.forward_port(8080) as tunnel:
            for _ in range(3):
                url = f"http://127.0.0.1:{tunnel.local_port}/"
                assert (elsewhere(httpx2.get, url)).text == "hello from port 8080\n"
        tunnel = workspace.forward_port(9001)

        def exchange() -> bytes:
            with socket.create_connection((tunnel.local_host, tunnel.local_port)) as local:
                local.sendall(b"abc")
                local.shutdown(socket.SHUT_WR)
                return local.recv(1000)

        assert (elsewhere(exchange)).startswith(b"3 ba7816bf")
        tunnel.close()
