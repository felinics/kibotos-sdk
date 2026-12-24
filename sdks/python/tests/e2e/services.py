"""Programs that listen in a workspace.

The conformance server has them already. In a real workspace this file is run by Python as root:

- 7 and SOCKET send everything back,
- 9000 greets and from then on only listens,
- 9001 answers with the size and SHA-256 of what it got, after the client is done,
- 9002 sends 4 MiB,
- 8080 speaks HTTP.
"""

from __future__ import annotations

import contextlib
import hashlib
import http.server
import os
import pathlib
import socket
import socketserver
import sys
import threading
import time
from typing import TYPE_CHECKING

if TYPE_CHECKING:
    from kibotos import Workspace

GREETING = b"hello from the greeter\n"
LARGE = 4 << 20
# The platform only connects to sockets here, and only when root owns them and mode is 0600.
SOCKET = "/run/kibotos/services/echo.sock"
# Why there is no socket, when the workspace does not allow it.
PROBLEM = "/root/no-socket.txt"


class Echo(socketserver.StreamRequestHandler):
    def handle(self) -> None:
        while data := self.request.recv(65536):
            self.request.sendall(data)


class Greeter(socketserver.StreamRequestHandler):
    def handle(self) -> None:
        self.request.sendall(GREETING)
        self.request.shutdown(socket.SHUT_WR)
        while self.request.recv(65536):
            pass


class Digest(socketserver.StreamRequestHandler):
    def handle(self) -> None:
        size, digest = 0, hashlib.sha256()
        while data := self.request.recv(65536):
            size += len(data)
            digest.update(data)
        self.request.sendall(f"{size} {digest.hexdigest()}\n".encode())


class Large(socketserver.StreamRequestHandler):
    def handle(self) -> None:
        self.request.sendall(bytes(LARGE))


class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self) -> None:
        body = b"hello from port 8080\n"
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


class TCPServer(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True


class UnixServer(socketserver.ThreadingMixIn, socketserver.UnixStreamServer):
    daemon_threads = True


def listen_on_the_socket() -> list[socketserver.BaseServer]:
    problem, path = pathlib.Path(PROBLEM), pathlib.Path(SOCKET)
    problem.unlink(missing_ok=True)
    try:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.unlink(missing_ok=True)
        server = UnixServer(SOCKET, Echo)
        path.chmod(0o600)
    except OSError as error:
        problem.write_text(str(error), "utf-8")
        return []
    return [server]


def serve() -> None:
    os.umask(0o022)
    handlers = {7: Echo, 8080: Page, 9000: Greeter, 9001: Digest, 9002: Large}
    # The ports come last, because start_services waits for them.
    servers = listen_on_the_socket()
    servers += [TCPServer(("127.0.0.1", port), handler) for port, handler in handlers.items()]
    for server in servers:
        threading.Thread(target=server.serve_forever).start()


def start_services(workspace: Workspace) -> None:
    from kibotos import KibotosError

    def listening() -> bool:
        try:
            with workspace.connect(9002):
                return True
        except KibotosError:
            return False

    if listening():
        return
    source = pathlib.Path(__file__).read_text("utf-8")
    workspace.files.write("/root/services.py", source, user="root")
    process = workspace.spawn(["python3", "/root/services.py"], user="root")
    process.detach()
    for _ in range(100):
        if listening():
            return
        time.sleep(0.2)
    raise AssertionError("the services in the workspace do not start")


def missing_socket(workspace: Workspace) -> str | None:
    """Why nothing listens on SOCKET, or None when something does."""
    from kibotos import NotFoundError

    try:
        return workspace.files.read_text(PROBLEM, user="root")
    except NotFoundError:
        return None


if __name__ == "__main__":
    with contextlib.suppress(KeyboardInterrupt):
        serve()
    sys.exit()
