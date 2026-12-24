"""Processes in a workspace, as far as it does no I/O."""

from __future__ import annotations

import base64
import math
import os
import secrets
import time
from collections.abc import Mapping, Sequence
from dataclasses import dataclass, field
from typing import Any, Final, Literal, TypeAlias, TypedDict, cast

from ._failures import can_retry
from ._gen import rpc
from ._session import refused
from .errors import APIConnectionError, APIError, ConflictError, NotFoundError, RateLimitError

OutputStream: TypeAlias = Literal["stdout", "stderr", "pty"] | str
TerminationReason: TypeAlias = (
    Literal["exited", "signaled", "timed_out", "memory_saturated", "out_of_memory"] | str
)
Argv: TypeAlias = Sequence[str]

DEFAULT_MAX_OUTPUT: Final = 10 << 20
INPUT_CHUNK_BYTES: Final = 64 << 10

_RESUME_SECONDS: Final = 120.0
_RESUME_FIRST_DELAY: Final = 0.2
_RESUME_MAX_DELAY: Final = 2.0


class PtySize(TypedDict):
    """The size of a terminal."""

    rows: int
    columns: int


@dataclass(frozen=True)
class OutputChunk:
    """Something a process wrote."""

    stream: OutputStream
    """``stdout``, ``stderr``, or ``pty`` for a process with a terminal."""
    data: bytes = field(repr=False)
    offset: int = 0
    """How many bytes the process had written to this stream before."""

    @property
    def text(self) -> str:
        """The data as text. A character that is split between two chunks is not readable."""
        return self.data.decode("utf-8", "replace")


@dataclass(frozen=True)
class ProcessResult:
    """How a process ended."""

    exit_code: int | None
    """None when the process did not exit by itself."""
    signal: int | None
    """The number of the signal that ended it."""
    termination_reason: TerminationReason
    """``exited``, ``signaled``, ``timed_out``, ``memory_saturated`` or ``out_of_memory``."""
    stdout_bytes: bytes = field(default=b"", repr=False)
    stderr_bytes: bytes = field(default=b"", repr=False)
    truncated: bool = False
    """Whether some of the output is missing."""

    @property
    def stdout(self) -> str:
        """The standard output as text, or what a process with a terminal wrote."""
        return self.stdout_bytes.decode("utf-8", "replace")

    @property
    def stderr(self) -> str:
        """The standard error as text."""
        return self.stderr_bytes.decode("utf-8", "replace")


def start_request(
    argv: Argv,
    *,
    cwd: str | os.PathLike[str] | None,
    env: Mapping[str, str] | None,
    user: str | None,
    timeout: float | None,
    pty: PtySize | Mapping[str, int] | None,
    stdin: bool,
) -> rpc.StartRequest:
    if isinstance(argv, str):
        raise TypeError(
            'argv is a list of strings, for example ["ls", "-l"]. '
            'For shell syntax use ["sh", "-c", "..."].'
        )
    words = [os.fspath(word) for word in argv]
    if not words:
        raise ValueError("argv must not be empty")
    request: rpc.StartRequest = {"argv": words}
    if cwd is not None:
        request["workingDirectory"] = os.fspath(cwd)
    if env:
        request["environment"] = dict(env)
    if user is not None:
        request["user"] = user
    if timeout is not None:
        if not timeout > 0:
            raise ValueError("timeout must be positive")
        request["timeoutMillis"] = str(math.ceil(timeout * 1000))
    if pty is not None:
        request["pty"] = terminal_size(pty["rows"], pty["columns"])
    else:
        request["pipe"] = {"stdin": stdin}
    return request


def terminal_size(rows: int, columns: int) -> rpc.ProcessPtyMode:
    if not (0 < rows <= 65535 and 0 < columns <= 65535):
        raise ValueError("rows and columns must be between 1 and 65535")
    return {"rows": rows, "columns": columns}


def signal_name(signal: str | int) -> rpc.ProcessSignal:
    # Not every system the SDK runs on has these signals itself.
    name = {9: "SIGKILL", 15: "SIGTERM"}.get(signal, "") if isinstance(signal, int) else signal
    name = f"SIG{name.upper().removeprefix('SIG')}"
    if name not in ("SIGTERM", "SIGKILL"):
        raise ValueError(f"only SIGTERM and SIGKILL can be sent, got {signal!r}")
    return f"PROCESS_SIGNAL_{name}"


def _channel(stream: str) -> str:
    return f"OUTPUT_STREAM_{stream.upper()}"


def _stream(channel: object) -> str:
    return str(channel).removeprefix("OUTPUT_STREAM_").lower()


class ProcessState:
    """What is known of a process from the events of its streams."""

    def __init__(self, resume: Mapping[str, int] | None = None) -> None:
        self.id = ""
        self.pid = 0
        self.takes_writers = False
        self.input_offset: int | None = None
        self.offsets: dict[str, int] = dict(resume or {})
        """The next byte of every stream."""
        self.gap = False
        """Whether output was lost between two streams."""
        self.exited: rpc.ProcessExitedEvent | None = None

    def attach_request(self) -> rpc.AttachRequest:
        request: rpc.AttachRequest = {"execId": self.id}
        if self.offsets:
            request["resumeFrom"] = [
                {"channel": _channel(stream), "offset": str(offset)}
                for stream, offset in self.offsets.items()
            ]
        return request

    def attached(self, event: rpc.ProcessAttachedEvent) -> None:
        """The first event of every stream."""
        self.id = event.get("execId", "") or self.id
        self.pid = event.get("pid", self.pid)
        self.takes_writers = event.get("inputWriters", False)
        self.input_offset = int(event["inputOffset"]) if "inputOffset" in event else None
        for channel in event.get("channels", []):
            stream = _stream(channel.get("channel"))
            start = int(channel.get("start", channel.get("offset", "0")))
            if stream in self.offsets and start > self.offsets[stream]:
                self.gap = True
            self.offsets[stream] = max(start, self.offsets.get(stream, 0))

    def apply(self, event: rpc.StartResponse | rpc.AttachResponse) -> OutputChunk | None:
        """Takes in one event and returns the output in it that is new."""
        if "attached" in event:
            self.attached(event["attached"])
        elif "exited" in event:
            self.exited = event["exited"]
            for channel in self.exited.get("channels", []):
                stream = _stream(channel.get("channel"))
                if int(channel.get("finalOffset", "0")) > self.offsets.get(stream, 0):
                    self.gap = True
        elif "output" in event:
            output = event["output"]
            stream = _stream(output.get("channel"))
            data = base64.b64decode(output.get("data", ""))
            offset = int(output.get("offset", "0"))
            expected = self.offsets.get(stream, offset)
            if offset > expected:
                self.gap = True
            elif offset < expected:
                data = data[expected - offset :]
                offset = expected
            if data:
                self.offsets[stream] = offset + len(data)
                return OutputChunk(stream, data, offset)
        return None

    def result(self, output: Sequence[OutputChunk], dropped: bool) -> ProcessResult:
        event = self.exited or {}
        reason = str(event.get("terminationReason", "")).removeprefix("PROCESS_TERMINATION_REASON_")
        reason = reason.lower() if reason not in ("", "UNSPECIFIED") else "exited"
        signal = event.get("signal", 0)
        exit_code: int | None = event.get("exitCode", 0)
        # The server says -1 for a process that was ended, or 0, which would read like a success.
        if signal or (exit_code or 0) < 0 or (reason != "exited" and not exit_code):
            exit_code = None
        return ProcessResult(
            exit_code=exit_code,
            signal=signal or None,
            termination_reason=reason,
            stdout_bytes=b"".join(chunk.data for chunk in output if chunk.stream != "stderr"),
            stderr_bytes=b"".join(chunk.data for chunk in output if chunk.stream == "stderr"),
            truncated=self.gap or dropped,
        )


class Unread:
    """Output that was received and not yet read, up to a limit."""

    def __init__(self, limit: int) -> None:
        self.limit = limit
        self.chunks: list[OutputChunk] = []
        self.size = 0
        self.dropped = False

    @property
    def full(self) -> bool:
        return self.size >= self.limit

    def add(self, chunk: OutputChunk) -> None:
        room = self.limit - self.size
        if len(chunk.data) > room:
            self.dropped = True
            if room <= 0:
                return
            chunk = OutputChunk(chunk.stream, chunk.data[:room], chunk.offset)
        self.chunks.append(chunk)
        self.size += len(chunk.data)

    def take(self) -> OutputChunk | None:
        if not self.chunks:
            return None
        chunk = self.chunks.pop(0)
        self.size -= len(chunk.data)
        return chunk


class Resume:
    """How long to try to get a broken stream back."""

    def __init__(self) -> None:
        self._since: float | None = None
        self._delay = _RESUME_FIRST_DELAY

    def progress(self) -> None:
        self._since = None
        self._delay = _RESUME_FIRST_DELAY

    def delay(self, error: BaseException) -> float | None:
        """The seconds to sleep before the next attempt, or None to give up."""
        if not _can_resume(error):
            return None
        now = time.monotonic()
        if self._since is None:
            self._since = now
        elif now - self._since > _RESUME_SECONDS:
            return None
        delay = self._delay
        self._delay = min(delay * 2, _RESUME_MAX_DELAY)
        return delay


def _can_resume(error: BaseException) -> bool:
    if can_retry(error) or refused(error):
        return True
    # A reader that fell behind is disconnected. The output is kept for a while.
    return isinstance(error, RateLimitError) and error.details.get("stage") == "streaming_process"


def broken_stream() -> APIConnectionError:
    return APIConnectionError("The stream of the process ended before the process did")


def process_is_gone(error: BaseException) -> bool:
    """Whether input failed because the process does not take it any more."""
    if isinstance(error, NotFoundError):
        return True
    return isinstance(error, ConflictError) and error.details.get("stage") == "using_process"


class Input:
    """Numbers the input of a process, so that sending it again never writes it twice."""

    def __init__(self, state: ProcessState, *, exclusive: bool) -> None:
        self._writers = state.takes_writers
        # Without writers a position counts everybody's input, which only works for one sender.
        self._offset = state.input_offset if exclusive else None
        self._new_writer()

    def _new_writer(self) -> None:
        self._writer = secrets.token_hex(8)
        self._written = 0

    @property
    def repeatable(self) -> bool:
        return self._writers or self._offset is not None

    def request(self, id: str, data: bytes) -> rpc.SendInputRequest:
        request: rpc.SendInputRequest = {
            "execId": id,
            "data": base64.b64encode(data).decode("ascii"),
        }
        if self._writers:
            request["writer"] = {"id": self._writer, "offset": str(self._written)}
        elif self._offset is not None:
            request["inputOffset"] = str(self._offset)
        return request

    def accepted(self, size: int, response: rpc.SendInputResponse) -> None:
        if self._writers:
            self._written = int(response.get("writerOffset", self._written + size))
        elif self._offset is not None:
            self._offset = int(response.get("inputOffset", self._offset + size))

    def failed(self, error: APIError | APIConnectionError) -> None:
        """How much was written is unknown, so the next request must not depend on it."""
        self._new_writer()
        known = error.details.get("input_offset") if isinstance(error, APIError) else None
        self._offset = cast(Any, known) if self._offset is not None else None


def to_bytes(data: bytes | bytearray | memoryview | str) -> bytes:
    if isinstance(data, str):
        return data.encode()
    if isinstance(data, (bytes, bytearray, memoryview)):
        return bytes(data)
    raise TypeError(f"expected bytes or str, got {type(data).__name__}")
