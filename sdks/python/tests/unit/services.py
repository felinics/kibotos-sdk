"""A workspace whose ports can be connected to."""

from __future__ import annotations

import contextlib
import json
import threading
from collections.abc import Callable, Iterator
from urllib.parse import parse_qs, urlsplit

from websockets.exceptions import ConnectionClosed
from websockets.http11 import Request, Response
from websockets.sync.server import ServerConnection, serve

DATA, HALF_CLOSE, EOF = b"\x00", b"\x01", b"\x02"
Service = Callable[[ServerConnection], None]


class Services:
    """Serves connections with the functions in ``ports``, by port or path of the socket."""

    def __init__(self) -> None:
        self.ports: dict[str, Service] = {}
        self.refusals: list[tuple[int, dict[str, object]]] = []
        self.requests: list[Request] = []
        self.url = ""

    def answer(self, connection: ServerConnection, request: Request) -> Response | None:
        self.requests.append(request)
        if not self.refusals:
            return None
        status, body = self.refusals.pop(0)
        response = connection.respond(status, json.dumps(body))
        del response.headers["Content-Type"]
        response.headers["Content-Type"] = "application/json"
        return response

    def handle(self, connection: ServerConnection) -> None:
        assert connection.request is not None
        query = parse_qs(urlsplit(connection.request.path).query)
        service = self.ports[query.get("tcp_port", query.get("unix_path", [""]))[0]]
        with contextlib.suppress(ConnectionClosed):
            service(connection)


@contextlib.contextmanager
def services() -> Iterator[Services]:
    fake = Services()
    with serve(
        fake.handle, "127.0.0.1", 0, process_request=fake.answer, compression=None
    ) as server:
        port = server.socket.getsockname()[1]
        fake.url = f"http://127.0.0.1:{port}"
        threading.Thread(target=server.serve_forever, daemon=True).start()
        yield fake


def echo(connection: ServerConnection) -> None:
    """Sends everything back, and ends when the client has nothing more to say."""
    for message in connection:
        assert isinstance(message, bytes)
        if message == HALF_CLOSE:
            connection.send(EOF)
            return
        assert message[:1] == DATA
        assert 1 < len(message) <= 32769
        connection.send(message)


def hangs_up(connection: ServerConnection) -> None:
    """Says something and ends without having been asked."""
    connection.send(DATA + b"bye")
    connection.send(EOF)


def fails(code: int, reason: str) -> Service:
    def service(connection: ServerConnection) -> None:
        connection.send(DATA + b"some")
        connection.close(code, reason)

    return service
