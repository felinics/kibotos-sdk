"""An API and a workspace on a local port, whose answers a test writes down one by one.

Connections are real, so that they can break in the middle of an answer.
"""

from __future__ import annotations

import base64
import contextlib
import json
import struct
import threading
import urllib.parse
from collections.abc import Callable, Iterable, Mapping
from dataclasses import dataclass, field
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any

from kibotos._gen import rpc

WORKSPACE_ID = "wks_1"
SESSIONS = f"/v1/workspaces/{WORKSPACE_ID}/sessions"
PROCESS = "/kibotos.ctrl.v1.ProcessService"
FILESYSTEM = "/kibotos.ctrl.v1.FilesystemService"
DESKTOP = "/kibotos.ctrl.v1.DesktopService"


@dataclass
class Request:
    method: str
    path: str
    query: dict[str, list[str]]
    headers: dict[str, str]
    body: bytes

    @property
    def json(self) -> Any:
        return json.loads(self.body)

    @property
    def message(self) -> Any:
        """The message in the body of a call that is answered with a stream."""
        return json.loads(self.body[5:])


@dataclass
class Reply:
    status: int = 200
    body: Any = b""
    headers: Mapping[str, str] = field(default_factory=dict)
    cut: bool = False
    """Whether the connection breaks after the body, which promised to be longer."""


@dataclass
class Stream:
    """Messages one by one. A function among them runs when it is its turn."""

    messages: Iterable[Mapping[str, Any] | bytes | Callable[[], object]]
    end: Mapping[str, Any] | None = field(default_factory=dict)
    """The end of the stream. None breaks the connection instead."""


Answer = Reply | Stream | Callable[[Request], "Reply | Stream"]


class NoAnswer(Exception):
    """Break the connection without an answer."""


class Fake:
    def __init__(self) -> None:
        self.requests: list[Request] = []
        self.unexpected: list[str] = []
        self._answers: dict[tuple[str, str], list[Answer]] = {}
        self._always: dict[tuple[str, str], Answer] = {}
        fake = self

        class Handler(BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"
            timeout = 30

            def handle_one_request(self) -> None:
                try:
                    super().handle_one_request()
                except (ConnectionError, NoAnswer):
                    self.close_connection = True

            def handle(self) -> None:
                with contextlib.suppress(ConnectionError):
                    super().handle()

            def log_message(self, format: str, *_: object) -> None:
                pass

            def __getattr__(self, name: str) -> Any:
                if name.startswith("do_"):
                    return lambda: fake._serve(self)
                raise AttributeError(name)

        class Server(ThreadingHTTPServer):
            daemon_threads = True

            def handle_error(self, request: Any, client_address: Any) -> None:
                pass

        self._server = Server(("127.0.0.1", 0), Handler)
        self.url = f"http://127.0.0.1:{self._server.server_address[1]}"
        self.endpoint = self.url
        self.generation = 1
        self.max_request_body_bytes = 0
        self.expires_at = "2099-01-01T00:00:00Z"
        self.sessions = 0
        self.always("POST", SESSIONS, self.session)

    def __enter__(self) -> Fake:
        threading.Thread(target=self._server.serve_forever, args=(0.01,), daemon=True).start()
        return self

    def __exit__(self, *_: object) -> None:
        self._server.shutdown()
        self._server.server_close()

    def verify(self) -> None:
        assert not self.unexpected
        left = {key: len(answers) for key, answers in self._answers.items() if answers}
        assert not left, "answers nobody asked for"

    def on(self, method: str, path: str, *answers: Answer) -> None:
        """The next answers of an endpoint, one for each request."""
        self._answers.setdefault((method, path), []).extend(answers)

    def always(self, method: str, path: str, answer: Answer) -> None:
        self._always[method, path] = answer

    def rpc(self, procedure: str, *answers: Answer) -> None:
        self.on("POST", procedure, *answers)

    def received(self, path: str, method: str = "POST") -> list[Request]:
        return [r for r in self.requests if r.path == path and r.method == method]

    def session(self, request: Request) -> Reply:
        self.sessions += 1
        return Reply(
            201,
            {
                "credential": f"secret-{self.sessions}",
                "endpoint": self.endpoint,
                "expires_at": self.expires_at,
                "generation": self.generation,
                "id": f"ses_{self.sessions}",
                "max_request_body_bytes": self.max_request_body_bytes,
                "scopes": ["files:read"],
                "workspace_id": WORKSPACE_ID,
            },
        )

    def _serve(self, handler: BaseHTTPRequestHandler) -> None:
        parts = urllib.parse.urlsplit(handler.path)
        request = Request(
            method=handler.command,
            path=urllib.parse.unquote(parts.path),
            query=urllib.parse.parse_qs(parts.query, keep_blank_values=True),
            headers={name.lower(): value for name, value in handler.headers.items()},
            body=_body(handler),
        )
        self.requests.append(request)
        key = (request.method, request.path)
        answers = self._answers.get(key)
        answer = answers.pop(0) if answers else self._always.get(key)
        if answer is None:
            self.unexpected.append(f"{request.method} {request.path}")
            answer = Reply(500, {"error": {"code": "unexpected_request", "retryable": False}})
        if callable(answer):
            answer = answer(request)
        if isinstance(answer, Stream):
            _send_stream(handler, answer)
        else:
            _send(handler, answer)


def _body(handler: BaseHTTPRequestHandler) -> bytes:
    if handler.headers.get("Transfer-Encoding") != "chunked":
        return handler.rfile.read(int(handler.headers.get("Content-Length", "0")))
    body = b""
    while size := int(handler.rfile.readline(), 16):
        body += handler.rfile.read(size)
        handler.rfile.readline()
    handler.rfile.readline()
    return body


def _send(handler: BaseHTTPRequestHandler, reply: Reply) -> None:
    body = reply.body if isinstance(reply.body, bytes) else json.dumps(reply.body).encode()
    handler.send_response(reply.status)
    headers = {name.lower(): value for name, value in reply.headers.items()}
    if reply.status != 204:
        headers.setdefault("content-length", str(len(body) + (1 if reply.cut else 0)))
    for name, value in headers.items():
        handler.send_header(name, value)
    handler.end_headers()
    if handler.command != "HEAD":
        handler.wfile.write(body)
    if reply.cut:
        raise NoAnswer


def _send_stream(handler: BaseHTTPRequestHandler, stream: Stream) -> None:
    handler.send_response(200)
    handler.send_header("Content-Type", "application/connect+json")
    handler.send_header("Transfer-Encoding", "chunked")
    handler.end_headers()

    def chunk(data: bytes) -> None:
        handler.wfile.write(b"%x\r\n%s\r\n" % (len(data), data))
        handler.wfile.flush()

    for message in stream.messages:
        if callable(message):
            message()
        else:
            chunk(message if isinstance(message, bytes) else frame(message))
    if stream.end is None:
        raise NoAnswer
    chunk(frame(stream.end, 2))
    handler.wfile.write(b"0\r\n\r\n")


def frame(message: Mapping[str, Any], flags: int = 0) -> bytes:
    body = json.dumps(message).encode()
    return struct.pack(">BI", flags, len(body)) + body


def b64(data: bytes | str) -> str:
    return base64.b64encode(data.encode() if isinstance(data, str) else data).decode()


# The events of a process


def attached(
    offsets: Mapping[str, int] | None = None,
    *,
    starts: Mapping[str, int] | None = None,
    writers: bool = True,
    **more: Any,
) -> dict[str, Any]:
    channels = []
    for stream, offset in (offsets or {"stdout": 0, "stderr": 0}).items():
        channel = {"channel": f"OUTPUT_STREAM_{stream.upper()}", "offset": str(offset)}
        channel["start"] = str((starts or {}).get(stream, offset))
        channels.append(channel)
    event = {"pid": 7, "execId": "00000000000000aa", "channels": channels, "inputWriters": writers}
    return {"attached": {**event, **more}}


def output(data: str, offset: int, stream: str = "stdout") -> dict[str, Any]:
    channel = f"OUTPUT_STREAM_{stream.upper()}"
    return {"output": {"channel": channel, "offset": str(offset), "data": b64(data)}}


def exited(code: int = 0, **more: Any) -> dict[str, Any]:
    event: dict[str, Any] = {"terminationReason": "PROCESS_TERMINATION_REASON_EXITED", **more}
    if code:
        event["exitCode"] = code
    return {"exited": event}


# Errors


def detail(reason: str, *, retryable: bool = False, stage: str = "") -> dict[str, Any]:
    """An ErrorDetail as Connect sends it: in the binary form of Protocol Buffers."""
    data = bytes([1 << 3, _number(1, f"FAILURE_REASON_{reason.upper()}")])
    if stage:
        data += bytes([2 << 3, _number(2, f"FAILURE_STAGE_{stage.upper()}")])
    if retryable:
        data += bytes([3 << 3, 1])
    return {"type": rpc.ERROR_DETAIL_TYPE, "value": b64(data).rstrip("=")}


def _number(field: int, name: str) -> int:
    values = rpc.ERROR_DETAIL_FIELDS[field][1]
    assert not isinstance(values, str)
    return next(number for number, value in values.items() if value == name)


def rpc_failure(
    code: str, reason: str, *, retryable: bool = False, stage: str = "", message: str = "no"
) -> dict[str, Any]:
    return {
        "code": code,
        "message": message,
        "details": [detail(reason, retryable=retryable, stage=stage)],
    }


def file_failure(
    code: str, reason: str, *, retryable: bool = False, message: str = "no"
) -> dict[str, Any]:
    return {
        "code": code,
        "message": message,
        "detail": {"reason": f"FAILURE_REASON_{reason.upper()}", "retryable": retryable},
    }


def failure(code: str, *, retryable: bool = False, **more: Any) -> dict[str, Any]:
    error = {"code": code, "message": f"it is {code}", "retryable": retryable, **more}
    return {"error": {"request_id": "req_1", **error}}


def workspace(id: str = WORKSPACE_ID, status: str = "available", **more: Any) -> dict[str, Any]:
    return {
        "id": id,
        "name": None,
        "status": status,
        "zone": "global-1",
        "labels": {"team": "a"},
        "created_at": "2026-01-01T00:00:00Z",
        "updated_at": "2026-01-01T00:00:00.123456789Z",
        "directories": [],
        "directories_revision": 4,
        "directory_observations": [],
        "storage_observations": [],
        "guest_observation": None,
        "failure": None,
        "last_stop": None,
        "network": {
            "mode": "public_internet",
            "allow": [],
            "deny": [],
            "egresses": [],
            "resolvers": [],
            "revision": None,
            "applied": None,
        },
        "packs": [],
        "resources": {"vcpus": 2, "memory_mib": 4096, "disk_mib": 10240},
        "template": {"id": "python-3.12", "revision": "r1"},
        "timeout": None,
        "volume": None,
        "volumes": [],
        **more,
    }
