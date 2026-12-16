"""Internal HTTP transport, retry/backoff, and serialization helpers."""

from __future__ import annotations

import asyncio
import random
import math
import time
from time import monotonic as _monotonic
import urllib.parse
import uuid
from collections.abc import AsyncIterable, AsyncIterator, Iterable, Iterator, Mapping
from contextlib import asynccontextmanager, contextmanager
from typing import Any, Final

import httpx
from pydantic import BaseModel

from .errors import (
    APIConnectionError,
    APIError,
    RateLimitError,
    error_from_response,
    parse_retry_after,
)

SDK_VERSION: Final[str] = "0.2.0"
DEFAULT_BASE_URL: Final[str] = "https://api.kibo.to/v1"
DEFAULT_TIMEOUT: Final[float] = 30.0
DEFAULT_MAX_RETRIES: Final[int] = 3
DEFAULT_INITIAL_BACKOFF: Final[float] = 0.5
DEFAULT_MAX_BACKOFF: Final[float] = 8.0


class _UnsetType:
    """Sentinel type for distinguishing omitted optional arguments from explicit None."""

    def __repr__(self) -> str:
        return "UNSET"


UNSET: Final[_UnsetType] = _UnsetType()


def normalize_base_url(base_url: str | None) -> str:
    """Normalize base URL so it always ends with `/v1` and has no trailing slash."""
    if not base_url or not base_url.strip():
        return DEFAULT_BASE_URL
    cleaned = base_url.strip().rstrip("/")
    if cleaned.endswith("/v1"):
        return cleaned
    return f"{cleaned}/v1"


def encode_path_segment(value: str) -> str:
    """URL-encode a single path segment."""
    return urllib.parse.quote(value, safe="")


def serialize_labels(labels: Mapping[str, str] | None) -> list[tuple[str, str]]:
    """Serialize a label filter dict into `label.<k>=<v>` query tuples."""
    if not labels:
        return []
    return [(f"label.{k}", v) for k, v in labels.items()]


def query_params(**values: str | int | bool | None) -> list[tuple[str, str]]:
    return [
        (key, str(value).lower() if isinstance(value, bool) else str(value))
        for key, value in values.items()
        if value is not None
    ]


def to_payload(value: BaseModel | Mapping[str, Any]) -> dict[str, Any]:
    """Convert a Pydantic model or mapping to a JSON-serializable dict, dropping None fields."""
    if isinstance(value, BaseModel):
        return value.model_dump(mode="json", exclude_none=True)
    return {k: v for k, v in value.items() if v is not None}


def config_body(**fields: Any) -> dict[str, Any]:
    body: dict[str, Any] = {}
    for key, value in fields.items():
        if isinstance(value, BaseModel):
            body[key] = value.model_dump(mode="json", exclude_unset=True)
        elif isinstance(value, Mapping):
            body[key] = dict(value)
        elif value is not None:
            body[key] = value
    return body


class RetryBudgetExceeded(Exception):
    """A retry was abandoned because its backoff would outlast the caller's time budget.

    The last failure (an `APIError` or `APIConnectionError`) is chained as ``__cause__``.
    ``chunk_only`` means just the chunk's own limit ran out, not the wait budget.
    """

    def __init__(self, *, chunk_only: bool = False) -> None:
        super().__init__()
        self.chunk_only = chunk_only


def _check_retry_budget(
    started: float, delay: float, budget: float | None, last_error: BaseException
) -> None:
    if budget is not None and _monotonic() - started + delay >= budget:
        raise RetryBudgetExceeded() from last_error


def _retry_attempt(
    attempt: int,
    started: float,
    budget: float | None,
    chunk_limit: float | None,
    params: list[tuple[str, str]] | None,
    timeout: float | httpx.Timeout | None,
    last_error: BaseException | None,
) -> tuple[list[tuple[str, str]] | None, float | httpx.Timeout | None]:
    """Re-derive a retried wait attempt's server `timeout=` and client limit from what is left.

    Mirrors Go's per-chunk context: the whole chunk, retries included, ends at its original
    limit, and a retry never starts once the wait budget is spent.
    """
    if budget is None or attempt == 0:
        return params, timeout
    elapsed = _monotonic() - started
    remaining = budget - elapsed
    chunk_left = (chunk_limit if chunk_limit is not None else budget) - elapsed
    if remaining <= 0:
        raise RetryBudgetExceeded() from last_error
    if chunk_left <= 0:
        # Only this chunk's limit ran out; the wait loop polls again while budget remains.
        raise RetryBudgetExceeded(chunk_only=True) from last_error
    if params is not None:
        server = min(60, max(1, math.ceil(remaining)))
        params = [(k, str(server) if k == "timeout" else v) for k, v in params]
    if isinstance(timeout, (int, float)):
        timeout = min(float(timeout), chunk_left)
    return params, timeout


def _should_retry_error(error: APIError) -> bool:
    if error.code == "wait_timeout":
        return False
    return error.retryable


def _compute_backoff(
    attempt: int,
    *,
    retry_after: float | None = None,
    initial_backoff: float = DEFAULT_INITIAL_BACKOFF,
    max_backoff: float = DEFAULT_MAX_BACKOFF,
) -> float:
    if retry_after is not None:
        return max(0.0, retry_after)
    exp = min(max_backoff, initial_backoff * (2.0**attempt))
    return exp * random.uniform(0.5, 1.0)


def _build_headers(
    api_key: str,
    *,
    method: str,
    has_body: bool,
    idempotency_key: str | None = None,
    use_idempotency: bool | None = None,
) -> dict[str, str]:
    headers: dict[str, str] = {
        "Authorization": f"Bearer {api_key}",
        "Accept": "application/json",
        "User-Agent": f"kibotos-python/{SDK_VERSION}",
    }
    if has_body:
        headers["Content-Type"] = "application/json"
    if use_idempotency is True or (use_idempotency is None and method.upper() == "POST"):
        headers["Idempotency-Key"] = idempotency_key or str(uuid.uuid4())
    elif use_idempotency is not False and idempotency_key:
        headers["Idempotency-Key"] = idempotency_key
    return headers


def _parse_json_response(response: httpx.Response) -> Any:
    if response.status_code == 204 or not response.content:
        return None
    try:
        return response.json()
    except ValueError as exc:
        raise APIError(
            f"Invalid JSON response from Kibotos API (HTTP {response.status_code})",
            status=response.status_code,
            code="invalid_response",
            request_id=response.headers.get("Request-Id"),
            retryable=False,
        ) from exc


class SyncTransport:
    """Synchronous HTTP transport with retries, idempotency, and error mapping."""

    def __init__(
        self,
        *,
        api_key: str,
        base_url: str,
        timeout: float | httpx.Timeout = DEFAULT_TIMEOUT,
        max_retries: int = DEFAULT_MAX_RETRIES,
        http_client: httpx.Client | None = None,
        transport: httpx.BaseTransport | None = None,
        initial_backoff: float = DEFAULT_INITIAL_BACKOFF,
        max_backoff: float = DEFAULT_MAX_BACKOFF,
    ) -> None:
        self.api_key = api_key
        self.base_url = normalize_base_url(base_url)
        self.max_retries = max(0, max_retries)
        self._initial_backoff = initial_backoff
        self._max_backoff = max_backoff
        self._owns_client = http_client is None
        self._client = http_client or httpx.Client(
            timeout=timeout,
            transport=transport,
        )

    def close(self) -> None:
        if self._owns_client:
            self._client.close()

    def request(
        self,
        method: str,
        path: str,
        *,
        params: list[tuple[str, str]] | None = None,
        json_body: dict[str, Any] | None = None,
        content: bytes | Iterable[bytes] | None = None,
        idempotency_key: str | None = None,
        timeout: float | httpx.Timeout | None = None,
        replayable: bool = True,
        use_idempotency: bool | None = None,
        retry_timeouts: bool = True,
        retry_budget: float | None = None,
        chunk_limit: float | None = None,
    ) -> Any:
        url = f"{self.base_url}{path}"
        headers = _build_headers(
            self.api_key,
            method=method,
            has_body=json_body is not None,
            idempotency_key=idempotency_key,
            use_idempotency=use_idempotency,
        )
        if content is not None:
            headers["Content-Type"] = "application/octet-stream"
        max_retries = self.max_retries if replayable else 0
        started = _monotonic()
        last_error: BaseException | None = None

        for attempt in range(max_retries + 1):
            response: httpx.Response | None = None
            try:
                attempt_params, attempt_timeout = _retry_attempt(
                    attempt, started, retry_budget, chunk_limit, params, timeout, last_error
                )
                kwargs: dict[str, Any] = {
                    "headers": headers,
                    "params": attempt_params,
                    "json": json_body,
                }
                if attempt_timeout is not None:
                    kwargs["timeout"] = attempt_timeout
                if content is not None:
                    kwargs["content"] = content
                request = self._client.build_request(method, url, **kwargs)
                response = self._client.send(request, stream=True)
                try:
                    response.read()
                finally:
                    response.close()
            except httpx.TransportError as exc:
                if response is not None and response.status_code in (501, 507):
                    raise error_from_response(response) from exc
                timed_out = isinstance(exc, httpx.TimeoutException)
                conn_error = APIConnectionError(
                    f"Request to {method} {url} failed: {exc}",
                    original_error=exc,
                    timed_out=timed_out,
                )
                if attempt >= max_retries or (timed_out and not retry_timeouts):
                    raise conn_error from exc
                last_error = conn_error
                delay = _compute_backoff(
                    attempt,
                    initial_backoff=self._initial_backoff,
                    max_backoff=self._max_backoff,
                )
                _check_retry_budget(started, delay, retry_budget, conn_error)
                time.sleep(delay)
                continue

            if 200 <= response.status_code < 300:
                return _parse_json_response(response)

            error = error_from_response(response)
            if attempt < max_retries and _should_retry_error(error):
                retry_after = (
                    error.retry_after
                    if isinstance(error, RateLimitError)
                    else parse_retry_after(response.headers.get("Retry-After"))
                )
                delay = _compute_backoff(
                    attempt,
                    retry_after=retry_after,
                    initial_backoff=self._initial_backoff,
                    max_backoff=self._max_backoff,
                )
                last_error = error
                _check_retry_budget(started, delay, retry_budget, error)
                time.sleep(delay)
                continue
            raise error

        raise AssertionError("unreachable")

    @contextmanager
    def stream(
        self,
        method: str,
        path: str,
        *,
        params: list[tuple[str, str]] | None = None,
        json_body: dict[str, Any] | None = None,
        headers: Mapping[str, str],
        timeout: float | httpx.Timeout | None = None,
        success_statuses: tuple[int, ...] = (),
    ) -> Iterator[httpx.Response]:
        """Open a single streaming request and close it on context exit."""
        url = f"{self.base_url}{path}"
        request_headers = _build_headers(
            self.api_key, method=method, has_body=json_body is not None, use_idempotency=False,
        )
        request_headers.update(headers)
        try:
            with self._client.stream(
                method, url, params=tuple(params) if params is not None else None, json=json_body, headers=request_headers,
                timeout=httpx.USE_CLIENT_DEFAULT if timeout is None else timeout,
            ) as response:
                if not response.is_success and response.status_code not in success_statuses:
                    response.read()
                    raise error_from_response(response)
                yield response
        except httpx.TransportError as exc:
            raise APIConnectionError(
                f"Request to {method} {url} failed: {exc}", original_error=exc,
            ) from exc


class AsyncTransport:
    """Asynchronous HTTP transport with retries, idempotency, and error mapping."""

    def __init__(
        self,
        *,
        api_key: str,
        base_url: str,
        timeout: float | httpx.Timeout = DEFAULT_TIMEOUT,
        max_retries: int = DEFAULT_MAX_RETRIES,
        http_client: httpx.AsyncClient | None = None,
        transport: httpx.AsyncBaseTransport | None = None,
        initial_backoff: float = DEFAULT_INITIAL_BACKOFF,
        max_backoff: float = DEFAULT_MAX_BACKOFF,
    ) -> None:
        self.api_key = api_key
        self.base_url = normalize_base_url(base_url)
        self.max_retries = max(0, max_retries)
        self._initial_backoff = initial_backoff
        self._max_backoff = max_backoff
        self._owns_client = http_client is None
        self._client = http_client or httpx.AsyncClient(
            timeout=timeout,
            transport=transport,
        )

    async def aclose(self) -> None:
        if self._owns_client:
            await self._client.aclose()

    async def request(
        self,
        method: str,
        path: str,
        *,
        params: list[tuple[str, str]] | None = None,
        json_body: dict[str, Any] | None = None,
        content: bytes | AsyncIterable[bytes] | None = None,
        idempotency_key: str | None = None,
        timeout: float | httpx.Timeout | None = None,
        replayable: bool = True,
        use_idempotency: bool | None = None,
        retry_timeouts: bool = True,
        retry_budget: float | None = None,
        chunk_limit: float | None = None,
    ) -> Any:
        url = f"{self.base_url}{path}"
        headers = _build_headers(
            self.api_key,
            method=method,
            has_body=json_body is not None,
            idempotency_key=idempotency_key,
            use_idempotency=use_idempotency,
        )
        if content is not None:
            headers["Content-Type"] = "application/octet-stream"
        max_retries = self.max_retries if replayable else 0
        started = _monotonic()
        last_error: BaseException | None = None

        for attempt in range(max_retries + 1):
            response: httpx.Response | None = None
            try:
                attempt_params, attempt_timeout = _retry_attempt(
                    attempt, started, retry_budget, chunk_limit, params, timeout, last_error
                )
                kwargs: dict[str, Any] = {
                    "headers": headers,
                    "params": attempt_params,
                    "json": json_body,
                }
                if attempt_timeout is not None:
                    kwargs["timeout"] = attempt_timeout
                if content is not None:
                    kwargs["content"] = content
                request = self._client.build_request(method, url, **kwargs)
                response = await self._client.send(request, stream=True)
                try:
                    await response.aread()
                finally:
                    await response.aclose()
            except httpx.TransportError as exc:
                if response is not None and response.status_code in (501, 507):
                    raise error_from_response(response) from exc
                timed_out = isinstance(exc, httpx.TimeoutException)
                conn_error = APIConnectionError(
                    f"Request to {method} {url} failed: {exc}",
                    original_error=exc,
                    timed_out=timed_out,
                )
                if attempt >= max_retries or (timed_out and not retry_timeouts):
                    raise conn_error from exc
                last_error = conn_error
                delay = _compute_backoff(
                    attempt,
                    initial_backoff=self._initial_backoff,
                    max_backoff=self._max_backoff,
                )
                _check_retry_budget(started, delay, retry_budget, conn_error)
                await asyncio.sleep(delay)
                continue

            if 200 <= response.status_code < 300:
                return _parse_json_response(response)

            error = error_from_response(response)
            if attempt < max_retries and _should_retry_error(error):
                retry_after = (
                    error.retry_after
                    if isinstance(error, RateLimitError)
                    else parse_retry_after(response.headers.get("Retry-After"))
                )
                delay = _compute_backoff(
                    attempt,
                    retry_after=retry_after,
                    initial_backoff=self._initial_backoff,
                    max_backoff=self._max_backoff,
                )
                last_error = error
                _check_retry_budget(started, delay, retry_budget, error)
                await asyncio.sleep(delay)
                continue
            raise error

        raise AssertionError("unreachable")

    @asynccontextmanager
    async def stream(
        self,
        method: str,
        path: str,
        *,
        params: list[tuple[str, str]] | None = None,
        json_body: dict[str, Any] | None = None,
        headers: Mapping[str, str],
        timeout: float | httpx.Timeout | None = None,
        success_statuses: tuple[int, ...] = (),
    ) -> AsyncIterator[httpx.Response]:
        """Open a single streaming request and close it on context exit."""
        url = f"{self.base_url}{path}"
        request_headers = _build_headers(
            self.api_key, method=method, has_body=json_body is not None, use_idempotency=False,
        )
        request_headers.update(headers)
        try:
            async with self._client.stream(
                method, url, params=tuple(params) if params is not None else None, json=json_body, headers=request_headers,
                timeout=httpx.USE_CLIENT_DEFAULT if timeout is None else timeout,
            ) as response:
                if not response.is_success and response.status_code not in success_statuses:
                    await response.aread()
                    raise error_from_response(response)
                yield response
        except httpx.TransportError as exc:
            raise APIConnectionError(
                f"Request to {method} {url} failed: {exc}", original_error=exc,
            ) from exc
