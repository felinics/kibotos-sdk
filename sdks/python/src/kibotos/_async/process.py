"""Processes in a workspace."""

from __future__ import annotations

import contextlib
from collections.abc import AsyncIterator, Mapping

from .._connect import protocol_error
from .._gen import rpc
from .._process import (
    DEFAULT_MAX_OUTPUT,
    INPUT_CHUNK_BYTES,
    Input,
    OutputChunk,
    ProcessResult,
    ProcessState,
    Resume,
    Unread,
    broken_stream,
    process_is_gone,
    signal_name,
    terminal_size,
    to_bytes,
)
from .._session import restarted
from ..errors import APIConnectionError, APIError, KibotosError, NotFoundError
from ._io import Lock, background, sleep
from .session import AsyncDataPlane, AsyncRPC


class AsyncProcess:
    """A process in a workspace. ``workspace.spawn()`` and ``workspace.attach()`` return it.

    The process does not depend on this object: it goes on when the connection breaks, and the
    output is then continued where it stopped.
    """

    def __init__(self, plane: AsyncDataPlane, state: ProcessState, *, max_output: int) -> None:
        self._plane = plane
        self._state = state
        self._unread = Unread(max_output)
        self._resume = Resume()
        self._stream: AsyncIterator[rpc.StartResponse | rpc.AttachResponse] | None = None
        self._generation: int | None = None
        self._lock = Lock()
        self._input_lock = Lock()
        self._input: Input | None = None
        self._exclusive = False
        self._readers = 0
        self._detached = False

    @property
    def id(self) -> str:
        """Names the process in ``workspace.attach()``, also after it has ended."""
        return self._state.id

    @property
    def pid(self) -> int:
        """The PID in the workspace. Another process can have it later."""
        return self._state.pid

    @property
    def offsets(self) -> dict[str, int]:
        """How much output was received, for the argument ``resume`` of ``workspace.attach()``."""
        return dict(self._state.offsets)

    @property
    def output(self) -> AsyncIterator[OutputChunk]:
        """What the process writes, until it ends. Every chunk is delivered once."""
        return self._read()

    async def _read(self) -> AsyncIterator[OutputChunk]:
        self._readers += 1
        try:
            while True:
                chunk = self._unread.take()
                if chunk is None:
                    async with self._lock:
                        # Someone who waits for the process may have received it meanwhile.
                        chunk = self._unread.take()
                        if chunk is None:
                            if self._finished():
                                return
                            chunk = await self._receive()
                if chunk is not None:
                    yield chunk
        finally:
            self._readers -= 1

    async def wait(self) -> ProcessResult:
        """Waits until the process ends.

        The result has the output that was not read through ``output``, up to 10 MiB.
        """
        while True:
            async with self._lock:
                if self._finished():
                    if self._state.exited is None:
                        raise KibotosError(f"The process {self.id} was detached")
                    return self._state.result(self._unread.chunks, self._unread.dropped)
                # A full buffer waits for the reader. Without one the rest is dropped.
                waiting = self._unread.full and self._readers > 0
                if not waiting:
                    chunk = await self._receive()
                    if chunk is not None:
                        self._unread.add(chunk)
            if waiting:
                await sleep(0.05)

    async def write(self, data: bytes | str) -> None:
        """Sends input. The process must have been started with ``stdin=True`` or with ``pty``."""
        content = memoryview(to_bytes(data))
        async with self._input_lock:
            if self._input is None:
                self._input = Input(self._state, exclusive=self._exclusive)
            for start in range(0, len(content), INPUT_CHUNK_BYTES):
                part = bytes(content[start : start + INPUT_CHUNK_BYTES])
                client = rpc.AsyncProcessServiceClient(self._rpc(repeat=self._input.repeatable))
                try:
                    response = await client.send_input(self._input.request(self.id, part))
                except (APIError, APIConnectionError) as error:
                    self._input.failed(error)
                    raise
                self._input.accepted(len(part), response)

    async def close_stdin(self) -> None:
        """Ends the input, so that a process that reads all of it can go on."""
        async with self._input_lock:
            await self._control().close_stdin({"execId": self.id})

    async def resize(self, rows: int, columns: int) -> None:
        """Changes the size of the terminal of a process started with ``pty``."""
        size = terminal_size(rows, columns)
        await self._control().resize({"execId": self.id, **size})

    async def signal(self, signal: str | int) -> None:
        """Sends ``SIGTERM`` or ``SIGKILL``."""
        await self._control().send_signal({"execId": self.id, "signal": signal_name(signal)})

    async def terminate(self) -> None:
        """Asks the process to end, with ``SIGTERM``."""
        await self.signal("SIGTERM")

    async def kill(self) -> None:
        """Ends the process, with ``SIGKILL``."""
        await self.signal("SIGKILL")

    async def detach(self) -> None:
        """Stops listening and leaves the process running."""
        self._detached = True
        async with self._lock:
            await self._drop_stream()

    def _finished(self) -> bool:
        return self._detached or self._state.exited is not None

    def _rpc(self, *, repeat: bool) -> AsyncRPC:
        return AsyncRPC(self._plane, repeat=repeat)

    def _control(self) -> rpc.AsyncProcessServiceClient:
        return rpc.AsyncProcessServiceClient(self._rpc(repeat=True))

    async def _open(self, request: rpc.StartRequest | None) -> None:
        """Starts the process, or attaches to it."""
        carrier = self._rpc(repeat=request is None)
        client = rpc.AsyncProcessServiceClient(carrier)
        stream: AsyncIterator[rpc.StartResponse | rpc.AttachResponse]
        if request is not None:
            stream = client.start(request)
        else:
            stream = client.attach(self._state.attach_request())
        try:
            first = await anext(stream, None)
        except NotFoundError as error:
            if self._generation is not None and carrier.generation != self._generation:
                raise restarted(f"the process {self.id}") from error
            raise
        if first is None or "attached" not in first:
            raise protocol_error("a process stream without its first event")
        self._state.attached(first["attached"])
        self._generation = carrier.generation
        self._stream = stream

    async def _receive(self) -> OutputChunk | None:
        """The output in the next event, if there is any. A broken stream is resumed."""
        try:
            if self._stream is None:
                await self._open(None)
            assert self._stream is not None
            event = await anext(self._stream, None)
            if event is None:
                raise broken_stream()
        except (APIError, APIConnectionError) as error:
            self._stream = None
            delay = self._resume.delay(error)
            if delay is None:
                raise
        except BaseException:
            # A canceled call takes the stream with it. The next one opens another.
            self._stream = None
            raise
        else:
            self._resume.progress()
            chunk = self._state.apply(event)
            if self._state.exited is not None:
                await self._drop_stream()
            return chunk
        await sleep(delay)
        return None

    async def _drop_stream(self) -> None:
        stream, self._stream = self._stream, None
        if stream is not None:
            await stream.aclose()  # type: ignore[attr-defined]

    async def _feed(self, data: bytes, failures: list[KibotosError]) -> None:
        """Sends all of the input of ``exec``, which receives the output at the same time."""
        try:
            await self.write(data)
            await self.close_stdin()
        except KibotosError as error:
            # A process may end before it has read everything.
            if process_is_gone(error) or self._state.exited is not None:
                return
            failures.append(error)
            with contextlib.suppress(KibotosError):
                await self.kill()


async def spawn(
    plane: AsyncDataPlane, request: rpc.StartRequest, *, max_output: int = DEFAULT_MAX_OUTPUT
) -> AsyncProcess:
    process = AsyncProcess(plane, ProcessState(), max_output=max_output)
    process._exclusive = True
    await process._open(request)
    return process


async def attach(
    plane: AsyncDataPlane, process: str | int, resume: Mapping[str, int] | None
) -> AsyncProcess:
    state = ProcessState(resume)
    if isinstance(process, int):
        client = rpc.AsyncProcessServiceClient(AsyncRPC(plane, repeat=True))
        state.id = (await client.lookup({"pid": process})).get("execId", "")
    else:
        state.id = process
    if not state.id:
        raise ValueError("a process ID must not be empty")
    attached = AsyncProcess(plane, state, max_output=DEFAULT_MAX_OUTPUT)
    await attached._open(None)
    return attached


async def run(
    plane: AsyncDataPlane, request: rpc.StartRequest, *, stdin: bytes | None, max_output: int
) -> ProcessResult:
    """Runs a process to its end."""
    process = await spawn(plane, request, max_output=max_output)
    failures: list[KibotosError] = []
    feeder = background(process._feed, stdin, failures) if stdin is not None else None
    try:
        result = await process.wait()
    except BaseException:
        # Nobody would see its output any more.
        client = rpc.AsyncProcessServiceClient(AsyncRPC(plane, repeat=False, timeout=5))
        with contextlib.suppress(Exception):
            await client.send_signal({"execId": process.id, "signal": signal_name("SIGKILL")})
        await process.detach()
        raise
    finally:
        if feeder is not None:
            await feeder.stop()
    if failures:
        raise failures[0]
    return result
