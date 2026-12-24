"""Connections to ports and sockets of a workspace.

There is one implementation, for asyncio. The blocking SDK runs it on a thread of its own.
"""

from __future__ import annotations

import asyncio
import contextlib
import logging
import os
import socket
import ssl
import struct
import threading
from collections.abc import AsyncIterator, Awaitable, Callable, Coroutine
from typing import Any, Final, Self, TypeVar
from urllib.parse import urlencode

import httpx2
from websockets.asyncio.client import ClientConnection, connect
from websockets.exceptions import (
    ConnectionClosed,
    InvalidHandshake,
    InvalidStatus,
    InvalidURI,
)

from ._config import USER_AGENT
from ._failures import closed_error, file_error
from ._gen import service
from ._process import to_bytes
from ._session import SessionCredential, Target
from .errors import APIConnectionError, APIError, KibotosError

T = TypeVar("T")

_READ_BYTES: Final = service.MAX_DATA_PAYLOAD_BYTES
_OPEN_TIMEOUT: Final = 30.0
_CLOSE_TIMEOUT: Final = 2.0

logger = logging.getLogger("kibotos")

# At level DEBUG the library writes the credential to its log.
_silent = logging.getLogger("kibotos.websocket")
_silent.disabled = True


class _Connect(connect):
    def process_redirect(self, exc: Exception) -> Exception | str:
        # A redirect would hand the credential to another server.
        return exc


_ssl_context: ssl.SSLContext | None = None


def _tls() -> ssl.SSLContext:
    """The certificates the HTTP client trusts, too."""
    global _ssl_context
    if _ssl_context is None:
        _ssl_context = httpx2.create_ssl_context()
    return _ssl_context


async def open_connection(access: SessionCredential, target: Target) -> AsyncConnection:
    """Connects once. The server answers when the port or socket has accepted."""
    secure = access.endpoint.startswith("https://")
    url = f"ws{access.endpoint.removeprefix('http')}{service.PATH}?{urlencode(target.query())}"
    options: dict[str, Any] = {"ssl": _tls()} if secure else {}
    try:
        websocket = await _Connect(
            url,
            additional_headers={"Authorization": f"Bearer {access.credential}"},
            user_agent_header=USER_AGENT,
            compression=None,
            open_timeout=_OPEN_TIMEOUT,
            close_timeout=_CLOSE_TIMEOUT,
            # The server sends pings. It may be unable to answer ours while it waits for a slow reader.
            ping_interval=None,
            logger=_silent,
            **options,
        )
    except InvalidStatus as error:
        response = error.response
        headers = {name.lower(): value for name, value in response.headers.raw_items()}
        raise file_error(response.status_code, headers, bytes(response.body or b"")) from None
    except TimeoutError as error:
        raise APIConnectionError(
            "Connecting to the workspace took too long", timed_out=True
        ) from error
    except (OSError, InvalidHandshake, InvalidURI, ConnectionClosed, EOFError) as error:
        raise APIConnectionError(f"Connecting to the workspace failed: {error}") from error
    return AsyncConnection(websocket)


class AsyncConnection:
    """A stream of bytes to a port or socket in a workspace. Iterate over it to receive."""

    def __init__(self, websocket: ClientConnection) -> None:
        self._socket = websocket
        self._ended = False
        self._write_closed = False

    async def recv(self) -> bytes:
        """The next bytes, as many as have arrived together. Empty when the other side is done."""
        while not self._ended:
            try:
                message = await self._socket.recv()
            except ConnectionClosed as error:
                self._closed(error)
                break
            if not isinstance(message, bytes) or not message:
                raise APIConnectionError("The workspace sent a malformed message")
            if message[0] == service.OPCODE_DATA:
                return message[1:]
            if message[0] == service.OPCODE_EOF:
                self._ended = True
        return b""

    async def send(self, data: bytes | str) -> None:
        """Sends all of the bytes."""
        if self._write_closed:
            raise KibotosError("The connection was closed for writing")
        content = memoryview(to_bytes(data))
        for start in range(0, len(content), service.MAX_DATA_PAYLOAD_BYTES):
            part = content[start : start + service.MAX_DATA_PAYLOAD_BYTES]
            await self._send(bytes([service.OPCODE_DATA]) + part)

    async def close_write(self) -> None:
        """Tells the other side that nothing more follows. Receiving goes on."""
        if not self._write_closed:
            self._write_closed = True
            try:
                await self._socket.send(bytes([service.OPCODE_HALF_CLOSE]))
            except ConnectionClosed as error:
                # When the other side has ended normally there is nobody to tell.
                self._closed(error)

    async def close(self) -> None:
        """Ends the connection in both directions."""
        await self._socket.close()

    async def _send(self, message: bytes) -> None:
        try:
            await self._socket.send(message)
        except ConnectionClosed as error:
            self._closed(error)
            raise APIConnectionError("The connection to the workspace has ended") from None

    def _closed(self, error: ConnectionClosed) -> None:
        """Only close code 1000 is a success."""
        frame = error.rcvd
        if frame is not None and frame.code == 1000:
            self._ended = True
            return
        if frame is None and error.sent is not None:
            raise KibotosError("The connection was closed") from None
        raise closed_error(frame.code if frame else None, frame.reason if frame else "") from None

    async def __aiter__(self) -> AsyncIterator[bytes]:
        while data := await self.recv():
            yield data

    async def __aenter__(self) -> Self:
        return self

    async def __aexit__(self, *_: object) -> None:
        await self.close()


class AsyncTunnel:
    """A port on this computer that leads to one in a workspace."""

    def __init__(self, dial: Callable[[], Awaitable[AsyncConnection]]) -> None:
        self._dial = dial
        self._server: asyncio.Server | None = None
        self._connections: set[asyncio.Task[None]] = set()
        self.local_host = ""
        self.local_port = 0

    async def _open(self, host: str, port: int) -> Self:
        self._server = await asyncio.start_server(self._accept, host, port)
        self.local_host, self.local_port = self._server.sockets[0].getsockname()[:2]
        return self

    def _accept(self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        task = asyncio.get_running_loop().create_task(self._serve(reader, writer))
        self._connections.add(task)
        task.add_done_callback(self._connections.discard)

    async def _serve(self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        try:
            async with await self._dial() as connection:
                await _relay(connection, reader, writer)
        except (KibotosError, OSError) as error:
            logger.warning("A connection to local port %d ended: %s", self.local_port, error)
            _reset(writer)
        finally:
            writer.close()

    async def close(self) -> None:
        """Stops listening and ends the connections."""
        if self._server is not None:
            self._server.close()
        tasks = list(self._connections)
        for task in tasks:
            task.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)

    async def __aenter__(self) -> Self:
        return self

    async def __aexit__(self, *_: object) -> None:
        await self.close()


def _reset(writer: asyncio.StreamWriter) -> None:
    """Lets the local program see a broken connection instead of a normal end."""
    local = writer.get_extra_info("socket")
    if local is not None and local.fileno() >= 0:
        linger = struct.pack("hh" if os.name == "nt" else "ii", 1, 0)
        local.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, linger)
    writer.transport.abort()


async def _relay(
    connection: AsyncConnection, reader: asyncio.StreamReader, writer: asyncio.StreamWriter
) -> None:
    async def outwards() -> None:
        while data := await reader.read(_READ_BYTES):
            await connection.send(data)
        await connection.close_write()

    async def inwards() -> None:
        async for data in connection:
            writer.write(data)
            await writer.drain()
        with contextlib.suppress(OSError):
            writer.write_eof()

    sending = asyncio.create_task(outwards())
    receiving = asyncio.create_task(inwards())
    try:
        # When one direction fails, the other one has no use any more.
        await asyncio.gather(sending, receiving)
    finally:
        for task in (sending, receiving):
            task.cancel()
        await asyncio.gather(sending, receiving, return_exceptions=True)


class Portal:
    """An event loop on a thread of its own, for blocking callers."""

    def __init__(self) -> None:
        self._mutex = threading.Lock()
        self._loop: asyncio.AbstractEventLoop | None = None
        self._thread: threading.Thread | None = None

    def run(self, work: Coroutine[Any, Any, T]) -> T:
        future = asyncio.run_coroutine_threadsafe(work, self._running())
        try:
            return future.result()
        except BaseException:
            future.cancel()
            raise

    def _running(self) -> asyncio.AbstractEventLoop:
        with self._mutex:
            # After a fork the thread is gone.
            if self._loop is None or self._thread is None or not self._thread.is_alive():
                self._loop = asyncio.new_event_loop()
                self._thread = threading.Thread(
                    target=self._loop.run_forever, name="kibotos-connections", daemon=True
                )
                self._thread.start()
            return self._loop


portal: Final = Portal()

__all__ = ["APIError", "AsyncConnection", "AsyncTunnel", "open_connection", "portal"]
