"""What has no common form in asynchronous and blocking code. ``kibotos._async._io`` is the counterpart."""

from __future__ import annotations

import threading
import time
from collections import deque
from collections.abc import Callable, Iterable, Iterator
from typing import ParamSpec, Protocol, TypeVar, runtime_checkable

P = ParamSpec("P")
T = TypeVar("T")


@runtime_checkable
class Readable(Protocol):
    def read(self, size: int, /) -> bytes: ...


sleep = time.sleep


class Lock:
    """Hands itself to the thread that has waited longest, as the lock of asyncio does.

    With the lock of ``threading`` a thread in a loop could take it again and again.
    """

    def __init__(self) -> None:
        self._mutex = threading.Lock()
        self._held = False
        self._waiting: deque[threading.Lock] = deque()

    def __enter__(self) -> None:
        with self._mutex:
            if not self._held:
                self._held = True
                return
            turn = threading.Lock()
            turn.acquire()
            self._waiting.append(turn)
        try:
            turn.acquire()
        except BaseException:
            with self._mutex:
                waiting = turn in self._waiting
                if waiting:
                    self._waiting.remove(turn)
            if not waiting:
                self.__exit__()
            raise

    def __exit__(self, *_: object) -> None:
        with self._mutex:
            if self._waiting:
                self._waiting.popleft().release()
            else:
                self._held = False


def blocking(function: Callable[P, T], *args: P.args, **kwargs: P.kwargs) -> T:
    """Calls a function that may block, for example on a disk."""
    return function(*args, **kwargs)


class Background:
    """Something that runs next to the caller."""

    def __init__(self, work: Callable[[], None]) -> None:
        self._thread = threading.Thread(target=work, name="kibotos-input", daemon=True)
        self._thread.start()

    def stop(self) -> None:
        """Waits for the end, which comes soon when the process has ended."""
        self._thread.join(timeout=5)


def background(function: Callable[P, None], *args: P.args, **kwargs: P.kwargs) -> Background:
    return Background(lambda: function(*args, **kwargs))


def Opening(opened: T) -> T:
    """Only asynchronous code opens something in two steps."""
    return opened


def chunks_of(source: Iterable[bytes] | Readable, size: int) -> Iterator[bytes]:
    """The bytes of a stream, whichever kind it is."""
    if isinstance(source, Readable):
        while chunk := source.read(size):
            if not isinstance(chunk, bytes):
                raise TypeError("the stream must be opened in binary mode")
            yield chunk
    else:
        yield from source
