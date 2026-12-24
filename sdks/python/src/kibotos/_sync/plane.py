# Written by scripts/sync.py from _async/plane.py. DO NOT EDIT.
"""Calls to a workspace, which need a credential."""

from __future__ import annotations

from collections.abc import Callable, Iterator, Mapping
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
from .._gen.v1.models.workspace_session import WorkspaceSession
from .._retry import Retries
from .._session import (
    SessionCredential,
    Target,
    certainly_not_done,
    refused,
    restarted,
    session_credential,
    session_request,
)
from ..errors import APIConnectionError, APIError, ConflictError
from ._io import Lock, sleep
from .http import HTTP

T = TypeVar("T")


class Plane:
    """Gets credentials when they are needed, keeps them, and repeats calls that failed."""

    def __init__(self, http: HTTP) -> None:
        self.http = http
        self.insecure = http.config.root.startswith("http://")
        self._known: dict[Target | None, SessionCredential] = {}
        self._locks: dict[Target | None, Lock] = {}

    def _create(
        self, target: Target | None, renewed: SessionCredential | None
    ) -> SessionCredential:
        raise NotImplementedError

    def forget(self) -> None:
        """After a start or stop the credentials are of no use."""
        self._known.clear()

    def credential(
        self, target: Target | None = None, *, instead_of: SessionCredential | None = None
    ) -> SessionCredential:
        """The credential for calls, or for connections to one target.

        ``instead_of`` is one that is not wanted any more, because the workspace refused it.
        """
        known = self._known.get(target)
        if known is not None and known._fresh and known is not instead_of:
            return known
        # Concurrent calls wait for one request instead of each sending their own.
        with self._locks.setdefault(target, Lock()):
            known = self._known.get(target)
            if known is not None and known is instead_of:
                known = None
            if known is None or not known._fresh:
                known = self._known[target] = self._create(target, known)
            return known

    def renew(self) -> SessionCredential:
        return self.credential(instead_of=self._known.get(None))

    def attempt(
        self,
        send: Callable[[SessionCredential], T],
        *,
        repeat: bool,
        target: Target | None = None,
    ) -> T:
        """Runs ``send`` with a credential, and again where that cannot do any harm.

        ``repeat`` says that doing it twice is the same as doing it once.
        """
        retries = Retries(self.http.config, allowed=can_retry if repeat else certainly_not_done)
        access = self.credential(target)
        replaced = False
        while True:
            try:
                return send(access)
            except (APIError, APIConnectionError) as error:
                stale = refused(error) and not replaced
                delay = 0.0 if stale else retries.delay(error)
                if delay is None:
                    raise
            if delay:
                sleep(delay)
            access = self.credential(target, instead_of=access if stale else None)
            replaced = replaced or stale


class DataPlane(Plane):
    """The way to one workspace, or with ``pinned`` to the execution that is running now."""

    def __init__(self, http: HTTP, workspace_id: str, *, pinned: bool = False) -> None:
        super().__init__(http)
        self.workspace_id = workspace_id
        self._pinned = pinned
        self._generation: int | None = None

    def _create(
        self, target: Target | None, renewed: SessionCredential | None
    ) -> SessionCredential:
        expected = renewed.generation if renewed is not None else self._generation
        try:
            raw = self._request(target, expected)
        except ConflictError as error:
            if expected is None:
                raise
            if self._pinned:
                # A workspace that is available only refuses because of the generation.
                if error.code == "conflict" or error.details.get("current_status") == "available":
                    raise restarted("this session. Open another one with open_session()") from error
                raise
            # The workspace was restarted since.
            raw = self._request(target, None)
        if self._pinned:
            self._generation = raw.generation
        return session_credential(raw, insecure=self.insecure)

    def _request(self, target: Target | None, generation: int | None) -> WorkspaceSession:
        return self.http.call(
            create_workspace_session._get_kwargs(
                self.workspace_id,
                body=session_request(target, generation),
                idempotency_key=request_key(None),
            ),
            create_workspace_session._parse_response,
        )


class RPC:
    """Carries the calls of a generated client over the Connect protocol."""

    def __init__(
        self,
        plane: DataPlane,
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

    def unary(self, procedure: str, request: Mapping[str, Any]) -> dict[str, Any]:
        http = self._plane.http
        body = encode(request)
        limit = self._timeout if self._timeout is not None else http.config.timeout

        def send(access: SessionCredential) -> dict[str, Any]:
            self.generation = access.generation
            response = http.open(
                "POST",
                access.endpoint + procedure,
                credential=access.credential,
                headers=UNARY_HEADERS,
                content=body,
                timeout=limit,
                read_timeout=limit + self._work,
            )
            answer = http.read(response, limit + self._work, MAX_UNARY_BYTES)
            if response.status_code != 200:
                raise rpc_error_response(response.status_code, response.headers, answer)
            return decode(answer)

        return self._plane.attempt(send, repeat=self._repeat)

    def stream(self, procedure: str, request: Mapping[str, Any]) -> Iterator[dict[str, Any]]:
        http = self._plane.http
        body = encode_frame(request)

        def send(access: SessionCredential) -> tuple[Messages, dict[str, Any] | None]:
            self.generation = access.generation
            response = http.open(
                "POST",
                access.endpoint + procedure,
                credential=access.credential,
                headers=STREAM_HEADERS,
                content=body,
                read_timeout=STREAM_READ_TIMEOUT,
            )
            if response.status_code != 200:
                answer = http.read(response, None, MAX_UNARY_BYTES)
                raise rpc_error_response(response.status_code, response.headers, answer)
            messages = Messages(response)
            # A refusal arrives as the end of the stream, before the first message.
            return messages, messages.next()

        messages, message = self._plane.attempt(send, repeat=self._repeat)
        try:
            while message is not None:
                yield message
                message = messages.next()
        finally:
            messages.close()


class Messages:
    """The messages of one open stream."""

    def __init__(self, response: httpx2.Response) -> None:
        self._response = response
        self._chunks = response.iter_raw()
        self._decoder = FrameDecoder()
        self._ready: Iterator[dict[str, Any]] = iter(())

    def next(self) -> dict[str, Any] | None:
        """The next message, or None at the end of the stream."""
        try:
            while True:
                message = next(self._ready, None)
                if message is not None:
                    return message
                chunk = next(self._chunks, None)
                if chunk is None:
                    self._decoder.finish()
                    self.close()
                    return None
                self._ready = self._decoder.feed(chunk)
        except httpx2.RequestError as error:
            self.close()
            raise connection_error(error, STREAM_READ_TIMEOUT) from error
        except BaseException:
            self.close()
            raise

    def close(self) -> None:
        self._response.close()
