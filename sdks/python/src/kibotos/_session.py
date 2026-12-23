"""Credentials for one execution of a workspace. No I/O."""

from __future__ import annotations

import datetime
import time
from dataclasses import dataclass, field
from typing import Final
from urllib.parse import urlsplit

from ._failures import can_retry
from ._gen.v1.models.build_upload import BuildUpload
from ._gen.v1.models.create_workspace_session_request import CreateWorkspaceSessionRequest
from ._gen.v1.models.service_target import ServiceTarget
from ._gen.v1.models.workspace_session import WorkspaceSession
from .errors import APIConnectionError, APIError, ConflictError, KibotosError, RateLimitError

_MARGIN: Final = 60.0
_SHORTEST_USE: Final = 30.0


@dataclass(frozen=True)
class Target:
    """A port or socket in a workspace. A session names the ones it may connect to."""

    port: int | None = None
    family: str | None = None
    path: str | None = None

    def query(self) -> dict[str, str]:
        if self.path is not None:
            return {"unix_path": self.path}
        return {"tcp_family": str(self.family), "tcp_port": str(self.port)}


def port_target(port: int, family: str) -> Target:
    if isinstance(port, bool) or not isinstance(port, int) or not 1 <= port <= 65535:
        raise ValueError(f"port must be between 1 and 65535, got {port!r}")
    if family not in ("ipv4", "ipv6"):
        raise ValueError(f"family must be 'ipv4' or 'ipv6', got {family!r}")
    return Target(port=port, family=family)


def socket_target(path: str) -> Target:
    if not path.startswith("/"):
        raise ValueError(f"path must be absolute, got {path!r}")
    return Target(path=path)


@dataclass(frozen=True)
class Session:
    id: str
    origin: str
    credential: str = field(repr=False)
    generation: int
    max_request_body_bytes: int
    """0 when there is no limit."""
    renew_at: float
    """When to get another one, on the monotonic clock."""
    url: str | None = field(default=None, repr=False)
    """The only URL the credential is for. None when it is good for the whole workspace."""

    @property
    def fresh(self) -> bool:
        return time.monotonic() < self.renew_at


def session_request(
    target: Target | None, renewed: Session | None
) -> CreateWorkspaceSessionRequest:
    return CreateWorkspaceSessionRequest(
        expected_generation=renewed.generation if renewed is not None else None,
        service_targets=None
        if target is None
        else [ServiceTarget(tcp_family=target.family, tcp_port=target.port, unix_path=target.path)],
    )


def make_session(raw: WorkspaceSession, *, insecure: bool) -> Session:
    return Session(
        id=raw.id,
        origin=origin_of(raw.endpoint, insecure=insecure),
        credential=raw.credential,
        generation=raw.generation,
        max_request_body_bytes=raw.max_request_body_bytes,
        renew_at=renewal(raw.expires_at),
    )


def upload_session(raw: BuildUpload, *, insecure: bool) -> Session:
    return Session(
        id="",
        origin=origin_of(raw.url, insecure=insecure),
        credential=raw.credential,
        generation=0,
        max_request_body_bytes=raw.max_request_body_bytes,
        renew_at=renewal(raw.expires_at),
        url=raw.url,
    )


def origin_of(url: str, *, insecure: bool) -> str:
    """The origin to send a credential to.

    ``insecure`` allows plain HTTP, for an API that is itself reached that way.
    """
    parts = urlsplit(url)
    if not parts.netloc or parts.username is not None or parts.scheme not in ("https", "http"):
        raise KibotosError("The API returned an address that cannot be used")
    if parts.scheme != "https" and not insecure:
        raise KibotosError("The API returned an address without TLS, which is not used")
    return f"{parts.scheme}://{parts.netloc}"


def renewal(expires_at: datetime.datetime) -> float:
    """When to replace a credential, on the monotonic clock.

    A wrong clock on this computer must not cause a new credential for every call, so each one is
    used for a while. The server refuses it when it has really expired, and it is replaced then.
    """
    lifetime = (expires_at - datetime.datetime.now(datetime.UTC)).total_seconds()
    return time.monotonic() + max(lifetime - min(_MARGIN, lifetime / 4), _SHORTEST_USE)


def refused(error: BaseException) -> bool:
    """Whether a workspace did not accept the credential, in which case it did nothing."""
    if not isinstance(error, APIError):
        return False
    if error.reason is None:
        return error.code == "unauthenticated"
    return error.reason in ("unauthenticated", "session_expired", "session_revoked")


def certainly_not_done(error: BaseException) -> bool:
    """Whether a request that must not run twice can be sent again."""
    if isinstance(error, APIConnectionError):
        return not error.sent and can_retry(error)
    return isinstance(error, RateLimitError) and error.retryable


def restarted(what: str) -> ConflictError:
    return ConflictError(
        f"The workspace was restarted, which ended {what}",
        status=409,
        code="workspace_restarted",
    )
