"""Managed OCI registry credentials."""

from .._transport import AsyncTransport, SyncTransport, config_body
from ..models import RegistryCredential


class RegistryResource:
    def __init__(self, transport: SyncTransport) -> None:
        self._transport = transport

    def create_credential(
        self,
        *,
        zone: str | None = None,
        lifetime_seconds: int | None = None,
        idempotency_key: str | None = None,
    ) -> RegistryCredential:
        """Issue a push credential for 60 to 3600 seconds (default 3600)."""
        data = self._transport.request(
            "POST",
            "/registry/credentials",
            json_body=config_body(zone=zone, lifetime_seconds=lifetime_seconds),
            idempotency_key=idempotency_key,
        )
        return RegistryCredential.model_validate(data)


class AsyncRegistryResource:
    def __init__(self, transport: AsyncTransport) -> None:
        self._transport = transport

    async def create_credential(
        self,
        *,
        zone: str | None = None,
        lifetime_seconds: int | None = None,
        idempotency_key: str | None = None,
    ) -> RegistryCredential:
        """Issue a push credential for 60 to 3600 seconds (default 3600)."""
        data = await self._transport.request(
            "POST",
            "/registry/credentials",
            json_body=config_body(zone=zone, lifetime_seconds=lifetime_seconds),
            idempotency_key=idempotency_key,
        )
        return RegistryCredential.model_validate(data)
