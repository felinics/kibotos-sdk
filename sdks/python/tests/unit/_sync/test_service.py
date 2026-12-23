# Written by scripts/sync.py from _async/test_service.py. DO NOT EDIT.
from __future__ import annotations

import socket
from collections.abc import Iterator

import pytest

from kibotos import APIConnectionError, KibotosError, NotFoundError

from ..fake import SESSIONS, Fake, file_failure
from ..services import Services, echo, fails, hangs_up, services
from .tools import elsewhere, together, workspace_for


@pytest.fixture
def remote(fake: Fake) -> Iterator[Services]:
    with services() as running:
        fake.endpoint = running.url
        yield running


def test_connect(fake: Fake, remote: Services) -> None:
    remote.ports = {"7": echo, "/run/kibotos/services/echo.sock": echo}
    workspace = workspace_for(fake)
    data = b"0123456789" * 10_000
    with workspace.connect(7) as connection:
        connection.send(data)
        connection.close_write()
        connection.close_write()
        assert b"".join([part for part in connection]) == data
        assert connection.recv() == b""
        with pytest.raises(KibotosError, match="closed for writing"):
            connection.send(b"more")
    with workspace.connect_socket("/run/kibotos/services/echo.sock") as connection:
        connection.send("text")
        assert connection.recv() == b"text"
    with workspace.connect(7, family="ipv6") as connection:
        connection.send("text")
    assert [request.path for request in remote.requests] == [
        "/v1/service?tcp_family=ipv4&tcp_port=7",
        "/v1/service?unix_path=%2Frun%2Fkibotos%2Fservices%2Fecho.sock",
        "/v1/service?tcp_family=ipv6&tcp_port=7",
    ]
    assert remote.requests[0].headers["Authorization"] == "Bearer secret-1"
    # One session for each target.
    assert [request.json["service_targets"] for request in fake.received(SESSIONS)] == [
        [{"tcp_family": "ipv4", "tcp_port": 7}],
        [{"unix_path": "/run/kibotos/services/echo.sock"}],
        [{"tcp_family": "ipv6", "tcp_port": 7}],
    ]


def test_the_other_side_ends_first(fake: Fake, remote: Services) -> None:
    remote.ports = {"9": hangs_up}
    with workspace_for(fake).connect(9) as connection:
        assert [part for part in connection] == [b"bye"]


@pytest.mark.parametrize(("code", "reason"), [(1011, "it broke"), (4000, "")])
def test_an_end_that_is_not_a_success(fake: Fake, remote: Services, code: int, reason: str) -> None:
    remote.ports = {"9": fails(code, reason)}
    with workspace_for(fake).connect(9) as connection:
        assert connection.recv() == b"some"
        with pytest.raises(KibotosError, match=str(code)):
            connection.recv()


def test_a_port_nobody_listens_on(fake: Fake, remote: Services) -> None:
    remote.refusals = [(404, file_failure("not_found", "service_not_found"))]
    with pytest.raises(NotFoundError) as error:
        with workspace_for(fake).connect(9):
            pass
    assert error.value.reason == "service_not_found"


def test_connecting_with_an_expired_session(fake: Fake, remote: Services) -> None:
    remote.ports = {"7": echo}
    remote.refusals = [(401, file_failure("unauthenticated", "session_expired"))]
    with workspace_for(fake).connect(7) as connection:
        connection.send("text")
        assert connection.recv() == b"text"
    used = [request.headers["Authorization"] for request in remote.requests]
    assert used == ["Bearer secret-1", "Bearer secret-2"]


def test_no_connection(fake: Fake) -> None:
    fake.endpoint = "http://127.0.0.1:1"
    with pytest.raises(APIConnectionError, match="Connecting to the workspace failed") as error:
        workspace_for(fake, max_retries=1).connect(7)
    assert "secret" not in str(error.value)


def test_wrong_targets(fake: Fake) -> None:
    workspace = workspace_for(fake)
    with pytest.raises(ValueError, match="port"):
        workspace.connect(0)
    with pytest.raises(ValueError, match="absolute"):
        workspace.connect_socket("run/echo.sock")


def exchange(port: int, data: bytes) -> bytes:
    """What a program on this computer does."""
    with socket.create_connection(("127.0.0.1", port), timeout=10) as local:
        local.sendall(data)
        local.shutdown(socket.SHUT_WR)
        received = b""
        while part := local.recv(65536):
            received += part
        return received


def test_forward_port(fake: Fake, remote: Services, caplog: pytest.LogCaptureFixture) -> None:
    remote.ports = {"5432": echo}
    with workspace_for(fake).forward_port(5432) as tunnel:
        assert tunnel.local_host == "127.0.0.1"
        port = tunnel.local_port
        data = b"x" * 200_000
        answers = together(*[lambda: elsewhere(exchange, port, data)] * 4)
        assert answers == [data] * 4
    with pytest.raises(OSError):
        elsewhere(exchange, port, b"")
    assert fake.sessions == 1
    assert not caplog.records


def test_a_service_that_ends_first(
    fake: Fake, remote: Services, caplog: pytest.LogCaptureFixture
) -> None:
    remote.ports = {"9": hangs_up}
    with workspace_for(fake).forward_port(9) as tunnel:

        def listen() -> bytes:
            with socket.create_connection(("127.0.0.1", tunnel.local_port), timeout=10) as local:
                received = b""
                while part := local.recv(65536):
                    received += part
                return received

        assert elsewhere(listen) == b"bye"
        assert elsewhere(listen) == b"bye"
    assert not caplog.records


def test_a_connection_that_fails_is_reported(
    fake: Fake, remote: Services, caplog: pytest.LogCaptureFixture
) -> None:
    remote.refusals = [(404, file_failure("not_found", "service_not_found"))]
    with workspace_for(fake).forward_port(9) as tunnel:
        with pytest.raises(ConnectionResetError):
            elsewhere(exchange, tunnel.local_port, b"x")
    assert "service_not_found" in caplog.text or "not_found" in caplog.text


def test_a_tunnel_without_with(fake: Fake, remote: Services) -> None:
    remote.ports = {"7": echo}
    tunnel = workspace_for(fake).forward_port(7)
    assert elsewhere(exchange, tunnel.local_port, b"x") == b"x"
    tunnel.close()
    tunnel.close()
