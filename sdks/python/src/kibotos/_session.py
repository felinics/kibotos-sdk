"""Access to one execution of a workspace. No I/O."""

from __future__ import annotations

import datetime
import time
from collections.abc import Mapping
from dataclasses import dataclass, field
from typing import Any, Final
from urllib.parse import urlsplit

from ._convert import model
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


def service_target(service: ServiceTarget | Mapping[str, Any] | None) -> Target | None:
    """What a caller names. The family is IPv4 unless it is given."""
    if service is None:
        return None
    service = model(ServiceTarget, service)
    if service.unix_path is None:
        return port_target(service.tcp_port or 0, service.tcp_family or "ipv4")
    if service.tcp_port is not None or service.tcp_family is not None:
        raise ValueError("a service has a port or a unix_path, not both")
    return socket_target(service.unix_path)


@dataclass(frozen=True)
class Access:
    """A credential, and what it is good for."""

    endpoint: str
    """The only origin the credential may be sent to."""
    credential: str = field(repr=False)
    max_request_body_bytes: int
    """0 when there is no limit."""
    renew_at: float
    """When to get another one, on the monotonic clock."""
    session: WorkspaceSession | None = None
    """What the API returned, unless this is for the upload of a build."""
    url: str | None = field(default=None, repr=False)
    """The only URL the credential is for. None when it is good for the whole workspace."""

    @property
    def fresh(self) -> bool:
        return time.monotonic() < self.renew_at

    @property
    def generation(self) -> int:
        """Counts the executions of the workspace: every start begins another one."""
        return self.session.generation if self.session is not None else 0


def session_request(target: Target | None, generation: int | None) -> CreateWorkspaceSessionRequest:
    return CreateWorkspaceSessionRequest(
        expected_generation=generation,
        service_targets=None
        if target is None
        else [ServiceTarget(tcp_family=target.family, tcp_port=target.port, unix_path=target.path)],
    )


def session_access(raw: WorkspaceSession, *, insecure: bool) -> Access:
    return Access(
        endpoint=origin_of(raw.endpoint, insecure=insecure),
        credential=raw.credential,
        max_request_body_bytes=raw.max_request_body_bytes,
        renew_at=renewal(raw.expires_at),
        session=raw,
    )


def upload_access(raw: BuildUpload, *, insecure: bool) -> Access:
    return Access(
        endpoint=origin_of(raw.url, insecure=insecure),
        credential=raw.credential,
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
