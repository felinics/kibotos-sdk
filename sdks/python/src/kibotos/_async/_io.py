"""What has no common form in asynchronous and blocking code. ``kibotos._sync._io`` is the counterpart."""

from __future__ import annotations

import asyncio
from collections.abc import AsyncIterable, AsyncIterator, Callable, Coroutine, Generator, Iterable
from typing import Any, Generic, ParamSpec, Protocol, TypeVar, cast, runtime_checkable

P = ParamSpec("P")
T = TypeVar("T")


@runtime_checkable
class Readable(Protocol):
    def read(self, size: int, /) -> bytes: ...


Lock = asyncio.Lock
sleep = asyncio.sleep


async def blocking(function: Callable[P, T], *args: P.args, **kwargs: P.kwargs) -> T:
    """Calls a function that may block, for example on a disk."""
    return await asyncio.to_thread(function, *args, **kwargs)


class Background:
    """Something that runs next to the caller."""

    def __init__(self, work: Coroutine[Any, Any, None]) -> None:
        self._task = asyncio.create_task(work)

    async def stop(self) -> None:
        """Ends it when it has not finished, and waits for the end."""
        self._task.cancel()
        await asyncio.wait([self._task])
        if not self._task.cancelled():
            self._task.exception()


def background(
    function: Callable[P, Coroutine[Any, Any, None]], *args: P.args, **kwargs: P.kwargs
) -> Background:
    return Background(function(*args, **kwargs))


class Resource(Protocol):
    async def close(self) -> None: ...


R = TypeVar("R", bound=Resource)


class Opening(Generic[R, T]):
    """Something that is being opened.

    Await it to get the opened object, which you close yourself, or use it with ``async with`` or
    ``async for``, which close it.
    """

    def __init__(self, opening: Coroutine[Any, Any, R]) -> None:
        self._opening = opening
        self._opened: R | None = None

    def __await__(self) -> Generator[Any, Any, R]:
        return self._opening.__await__()

    async def __aenter__(self) -> R:
        self._opened = await self._opening
        return self._opened

    async def __aexit__(self, *_: object) -> None:
        if self._opened is not None:
            await self._opened.close()

    async def __aiter__(self) -> AsyncIterator[T]:
        async with self as opened:
            async for item in cast(AsyncIterable[T], opened):
                yield item


async def chunks_of(
    source: AsyncIterable[bytes] | Iterable[bytes] | Readable, size: int
) -> AsyncIterator[bytes]:
    """The bytes of a stream, whichever kind it is."""
    if isinstance(source, AsyncIterable):
        async for chunk in source:
            yield chunk
    elif isinstance(source, Readable):
        while chunk := await asyncio.to_thread(source.read, size):
            if not isinstance(chunk, bytes):
                raise TypeError("the stream must be opened in binary mode")
            yield chunk
    else:
        iterator = iter(source)
        while (item := await asyncio.to_thread(next, iterator, None)) is not None:
            yield item
