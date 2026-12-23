"""Managed OCI registry credentials."""

from .._transport import AsyncTransport, SyncTransport, config_body
from ..models import RegistryCredential


class RegistryResource:
    def __init__(self, transport: SyncTransport) -> None:
        self._transport = transport

    def create_credential(
        self,
        *,
        repository: str,
        zone: str | None = None,
        lifetime_seconds: int | None = None,
        idempotency_key: str | None = None,
    ) -> RegistryCredential:
        """Issue a credential that pushes to a single repository.

        ``repository`` is below the repository prefix of the organization and has no tag or
        digest, such as ``images/runner``. The credential is valid for 60 to 3600 seconds
        (default 3600).
        """
        data = self._transport.request(
            "POST",
            "/registry/credentials",
            json_body=config_body(
                repository=repository, zone=zone, lifetime_seconds=lifetime_seconds
            ),
            idempotency_key=idempotency_key,
        )
        return RegistryCredential.model_validate(data)


class AsyncRegistryResource:
    def __init__(self, transport: AsyncTransport) -> None:
        self._transport = transport

    async def create_credential(
        self,
        *,
        repository: str,
        zone: str | None = None,
        lifetime_seconds: int | None = None,
        idempotency_key: str | None = None,
    ) -> RegistryCredential:
        """Issue a credential that pushes to a single repository.

        ``repository`` is below the repository prefix of the organization and has no tag or
        digest, such as ``images/runner``. The credential is valid for 60 to 3600 seconds
        (default 3600).
        """
        data = await self._transport.request(
            "POST",
            "/registry/credentials",
            json_body=config_body(
                repository=repository, zone=zone, lifetime_seconds=lifetime_seconds
            ),
            idempotency_key=idempotency_key,
        )
        return RegistryCredential.model_validate(data)
