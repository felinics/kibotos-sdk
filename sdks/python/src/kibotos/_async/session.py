"""Calls to a workspace, which need a session."""

from __future__ import annotations

from collections.abc import AsyncIterator, Awaitable, Callable, Iterator, Mapping
from typing import Any, TypeVar

import httpx2

from .._connect import (
    MAX_UNARY_BYTES,
    STREAM_HEADERS,
    STREAM_READ_TIMEOUT,
    UNARY_HEADERS,
    FrameDecoder,
    decode,
    encode,
    encode_frame,
)
from .._convert import request_key
from .._failures import can_retry, connection_error, rpc_error_response
from .._gen.v1.api.workspaces import create_workspace_session
from .._retry import Retries
from .._session import (
    Session,
    Target,
    certainly_not_done,
    make_session,
    refused,
    session_request,
)
from ..errors import APIConnectionError, APIError, ConflictError
from ._io import Lock, sleep
from .http import AsyncHTTP

T = TypeVar("T")


class AsyncPlane:
    """Gets credentials when they are needed, keeps them, and repeats calls that failed."""

    def __init__(self, http: AsyncHTTP) -> None:
        self.http = http
        self.insecure = http.config.root.startswith("http://")
        self._sessions: dict[Target | None, Session] = {}
        self._locks: dict[Target | None, Lock] = {}

    async def _create(self, target: Target | None, renewed: Session | None) -> Session:
        raise NotImplementedError

    def forget(self) -> None:
        """After a start or stop the sessions are of no use."""
        self._sessions.clear()

    async def session(
        self, target: Target | None = None, *, instead_of: Session | None = None
    ) -> Session:
        """The session for calls, or for connections to one target.

        ``instead_of`` is one the workspace refused.
        """
        known = self._sessions.get(target)
        if known is not None and known.fresh and known is not instead_of:
            return known
        # Concurrent calls wait for one request instead of each sending their own.
        async with self._locks.setdefault(target, Lock()):
            known = self._sessions.get(target)
            if known is not None and known is instead_of:
                known = None
            if known is not None and known.fresh:
                return known
            try:
                session = await self._create(target, known)
            except ConflictError:
                if known is None:
                    raise
                # The workspace was restarted since.
                session = await self._create(target, None)
            self._sessions[target] = session
            return session

    async def attempt(
        self,
        send: Callable[[Session], Awaitable[T]],
        *,
        repeat: bool,
        target: Target | None = None,
    ) -> T:
        """Runs ``send`` with a session, and again where that cannot do any harm.

        ``repeat`` says that doing it twice is the same as doing it once.
        """
        retries = Retries(self.http.config, allowed=can_retry if repeat else certainly_not_done)
        session = await self.session(target)
        replaced = False
        while True:
            try:
                return await send(session)
            except (APIError, APIConnectionError) as error:
                stale = refused(error) and not replaced
                delay = 0.0 if stale else retries.delay(error)
                if delay is None:
                    raise
            if delay:
                await sleep(delay)
            session = await self.session(target, instead_of=session if stale else None)
            replaced = replaced or stale


class AsyncDataPlane(AsyncPlane):
    """The way to one workspace."""

    def __init__(self, http: AsyncHTTP, workspace_id: str) -> None:
        super().__init__(http)
        self.workspace_id = workspace_id

    async def _create(self, target: Target | None, renewed: Session | None) -> Session:
        raw = await self.http.call(
            create_workspace_session._get_kwargs(
                self.workspace_id,
                body=session_request(target, renewed),
                idempotency_key=request_key(None),
            ),
            create_workspace_session._parse_response,
        )
        return make_session(raw, insecure=self.insecure)


class AsyncRPC:
    """Carries the calls of a generated client over the Connect protocol."""

    def __init__(
        self,
        plane: AsyncDataPlane,
        *,
        repeat: bool,
        timeout: float | None = None,
        work: float = 0,
    ) -> None:
        """``work`` is how many seconds longer than usual the answer may take."""
        self._plane = plane
        self._work = work
        self._repeat = repeat
        self._timeout = timeout
        self.generation: int | None = None
        """The execution of the workspace that was asked last."""

    async def unary(self, procedure: str, request: Mapping[str, Any]) -> dict[str, Any]:
        http = self._plane.http
        body = encode(request)
        limit = self._timeout if self._timeout is not None else http.config.timeout

        async def send(session: Session) -> dict[str, Any]:
            self.generation = session.generation
            response = await http.open(
                "POST",
                session.origin + procedure,
                credential=session.credential,
                headers=UNARY_HEADERS,
                content=body,
                timeout=limit,
                read_timeout=limit + self._work,
            )
            answer = await http.read(response, limit + self._work, MAX_UNARY_BYTES)
            if response.status_code != 200:
                raise rpc_error_response(response.status_code, response.headers, answer)
            return decode(answer)

        return await self._plane.attempt(send, repeat=self._repeat)

    async def stream(
        self, procedure: str, request: Mapping[str, Any]
    ) -> AsyncIterator[dict[str, Any]]:
        http = self._plane.http
        body = encode_frame(request)

        async def send(session: Session) -> tuple[Messages, dict[str, Any] | None]:
            self.generation = session.generation
            response = await http.open(
                "POST",
                session.origin + procedure,
                credential=session.credential,
                headers=STREAM_HEADERS,
                content=body,
                read_timeout=STREAM_READ_TIMEOUT,
            )
            if response.status_code != 200:
                answer = await http.read(response, None, MAX_UNARY_BYTES)
                raise rpc_error_response(response.status_code, response.headers, answer)
            messages = Messages(response)
            # A refusal arrives as the end of the stream, before the first message.
            return messages, await messages.next()

        messages, message = await self._plane.attempt(send, repeat=self._repeat)
        try:
            while message is not None:
                yield message
                message = await messages.next()
        finally:
            await messages.close()


class Messages:
    """The messages of one open stream."""

    def __init__(self, response: httpx2.Response) -> None:
        self._response = response
        self._chunks = response.aiter_raw()
        self._decoder = FrameDecoder()
        self._ready: Iterator[dict[str, Any]] = iter(())

    async def next(self) -> dict[str, Any] | None:
        """The next message, or None at the end of the stream."""
        try:
            while True:
                message = next(self._ready, None)
                if message is not None:
                    return message
                chunk = await anext(self._chunks, None)
                if chunk is None:
                    self._decoder.finish()
                    await self.close()
                    return None
                self._ready = self._decoder.feed(chunk)
        except httpx2.RequestError as error:
            await self.close()
            raise connection_error(error, STREAM_READ_TIMEOUT) from error
        except BaseException:
            await self.close()
            raise

    async def close(self) -> None:
        await self._response.aclose()
