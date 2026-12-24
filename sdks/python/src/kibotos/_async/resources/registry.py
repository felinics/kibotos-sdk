from __future__ import annotations

from ..._gen.v1.api.registry import create_registry_credential
from ..._gen.v1.models.create_registry_credential_request import CreateRegistryCredentialRequest
from ..._gen.v1.models.registry_credential import RegistryCredential
from ..http import AsyncHTTP


class AsyncRegistry:
    """The container registry for images of templates and Packs: ``client.registry``."""

    def __init__(self, http: AsyncHTTP) -> None:
        self._http = http

    async def create_credential(
        self, repository: str, *, zone: str | None = None, lifetime_seconds: int | None = None
    ) -> RegistryCredential:
        """Creates a login that may push images to one repository. Its password is shown once."""
        body = CreateRegistryCredentialRequest(
            repository=repository, zone=zone, lifetime_seconds=lifetime_seconds
        )
        return await self._http.call(
            create_registry_credential._get_kwargs(body=body),
            create_registry_credential._parse_response,
        )
