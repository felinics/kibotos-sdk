"""Access to one execution of a workspace. No I/O."""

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
class SessionCredential:
    """Access to one execution of a workspace, for requests of your own."""

    id: str
    """Names the session when you report a problem. It is not secret."""
    endpoint: str
    """The origin of the workspace, the only one the credential may be sent to."""
    credential: str = field(repr=False)
    """The bearer token. Keep it secret."""
    generation: int
    """Counts the executions of the workspace: every start begins another one."""
    expires_at: datetime.datetime
    max_request_body_bytes: int
    """The largest body of a request, or 0 when there is no limit."""
    scopes: tuple[str, ...]
    """What the credential allows, such as ``files:read``."""

    _renew_at: float = field(repr=False)
    """When to get another one, on the monotonic clock."""
    _url: str | None = field(default=None, repr=False)
    """The only URL the credential is for. None when it is good for the whole workspace."""

    @property
    def _fresh(self) -> bool:
        return time.monotonic() < self._renew_at


def session_request(target: Target | None, generation: int | None) -> CreateWorkspaceSessionRequest:
    return CreateWorkspaceSessionRequest(
        expected_generation=generation,
        service_targets=None
        if target is None
        else [ServiceTarget(tcp_family=target.family, tcp_port=target.port, unix_path=target.path)],
    )


def session_credential(raw: WorkspaceSession, *, insecure: bool) -> SessionCredential:
    return SessionCredential(
        id=raw.id,
        endpoint=origin_of(raw.endpoint, insecure=insecure),
        credential=raw.credential,
        generation=raw.generation,
        expires_at=raw.expires_at,
        max_request_body_bytes=raw.max_request_body_bytes,
        scopes=tuple(raw.scopes),
        _renew_at=renewal(raw.expires_at),
    )


def upload_credential(raw: BuildUpload, *, insecure: bool) -> SessionCredential:
    return SessionCredential(
        id="",
        endpoint=origin_of(raw.url, insecure=insecure),
        credential=raw.credential,
        generation=0,
        expires_at=raw.expires_at,
        max_request_body_bytes=raw.max_request_body_bytes,
        scopes=(),
        _renew_at=renewal(raw.expires_at),
        _url=raw.url,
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
