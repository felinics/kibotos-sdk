"""Programs that listen in a workspace.

The conformance server has them already. In a real workspace this file is run by Python as root:

- 7 and /run/echo.sock send everything back,
- 9000 greets and from then on only listens,
- 9001 answers with the size and SHA-256 of what it got, after the client is done,
- 9002 sends 4 MiB,
- 8080 speaks HTTP.
"""

from __future__ import annotations

import contextlib
import hashlib
import http.server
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


def serve() -> None:
    handlers = {7: Echo, 8080: Page, 9000: Greeter, 9001: Digest, 9002: Large}
    servers: list[socketserver.BaseServer] = [
        TCPServer(("127.0.0.1", port), handler) for port, handler in handlers.items()
    ]
    servers.append(UnixServer("/run/echo.sock", Echo))
    pathlib.Path("/run/echo.sock").chmod(0o666)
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


if __name__ == "__main__":
    with contextlib.suppress(KeyboardInterrupt):
        serve()
    sys.exit()
