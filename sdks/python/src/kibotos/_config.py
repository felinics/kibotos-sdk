"""Settings of a client."""

from __future__ import annotations

import os
from collections.abc import Mapping
from dataclasses import dataclass, field
from typing import Final
from urllib.parse import urlsplit

from ._version import __version__

USER_AGENT: Final = f"kibotos-python/{__version__}"
DEFAULT_BASE_URL: Final = "https://api.kibo.to/v1"
DEFAULT_TIMEOUT: Final = 30.0
DEFAULT_MAX_RETRIES: Final = 3
DEFAULT_INITIAL_BACKOFF: Final = 0.5
DEFAULT_MAX_BACKOFF: Final = 8.0


@dataclass(frozen=True)
class Config:
    api_key: str = field(repr=False)
    root: str
    """The base URL without the trailing /v1, which the paths of the contract carry."""
    timeout: float = DEFAULT_TIMEOUT
    max_retries: int = DEFAULT_MAX_RETRIES
    initial_backoff: float = DEFAULT_INITIAL_BACKOFF
    max_backoff: float = DEFAULT_MAX_BACKOFF
    headers: Mapping[str, str] = field(default_factory=dict, repr=False)
    """Sent with every request to the v1 API, never to a workspace."""

    @property
    def base_url(self) -> str:
        return f"{self.root}/v1"


def make_config(
    *,
    api_key: str | None,
    base_url: str | None,
    organization: str | None,
    headers: Mapping[str, str] | None,
    timeout: float,
    max_retries: int,
    initial_backoff: float,
    max_backoff: float,
) -> Config:
    key = (api_key if api_key is not None else os.environ.get("KIBOTOS_API_KEY", "")).strip()
    if not key:
        raise ValueError(
            "An API key is required: pass api_key=... or set the environment variable "
            "KIBOTOS_API_KEY."
        )
    if timeout <= 0:
        raise ValueError("timeout must be positive")
    url = (base_url or "").strip() or os.environ.get("KIBOTOS_API_URL", "").strip()
    url = (url or DEFAULT_BASE_URL).rstrip("/")
    parts = urlsplit(url)
    if parts.scheme not in ("http", "https") or not parts.netloc:
        raise ValueError(f"base_url must be an http or https URL, got {url!r}")
    extra = dict(headers or {})
    if organization is not None:
        extra["X-Kibotos-Organization"] = organization
    return Config(
        api_key=key,
        root=url.removesuffix("/v1").rstrip("/"),
        timeout=timeout,
        max_retries=max(0, max_retries),
        initial_backoff=initial_backoff,
        max_backoff=max_backoff,
        headers=extra,
    )
