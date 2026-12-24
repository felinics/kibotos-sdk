# Written by scripts/sync.py from _async/resources/registry.py. DO NOT EDIT.
from __future__ import annotations

from ..._gen.v1.api.registry import create_registry_credential
from ..._gen.v1.models.create_registry_credential_request import CreateRegistryCredentialRequest
from ..._gen.v1.models.registry_credential import RegistryCredential
from ..http import HTTP


class Registry:
    """The container registry for images of templates and Packs: ``client.registry``."""

    def __init__(self, http: HTTP) -> None:
        self._http = http

    def create_credential(
        self, repository: str, *, zone: str | None = None, lifetime_seconds: int | None = None
    ) -> RegistryCredential:
        """Creates a login that may push images to one repository. Its password is shown once."""
        body = CreateRegistryCredentialRequest(
            repository=repository, zone=zone, lifetime_seconds=lifetime_seconds
        )
        return self._http.call(
            create_registry_credential._get_kwargs(body=body),
            create_registry_credential._parse_response,
        )
