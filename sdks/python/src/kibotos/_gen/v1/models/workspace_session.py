from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.workspace_session_scope import (
    WorkspaceSessionScope,
    check_workspace_session_scope,
)

T = TypeVar("T", bound="WorkspaceSession")


@_attrs_define(kw_only=True)
class WorkspaceSession:
    """A short-lived credential for one execution of a workspace. Send the bearer credential only to the returned HTTPS
    origin. Never forward platform credentials or follow redirects.

        Attributes:
            credential (str): Bearer token for `endpoint`. Keep it secret.
            endpoint (str): HTTPS origin to send requests for files, processes, the desktop and services to.
            expires_at (datetime.datetime): When the credential expires. Create another session before then to continue.
            generation (int): Number of the execution the session belongs to. It changes with every start; the session ends
                with the execution.
            id (str): Identifier of the session. It is not secret and helps when you report a problem.
            max_request_body_bytes (int): Largest request body `endpoint` accepts, in bytes. Send larger files in parts. 0
                means no limit there.
            scopes (list[str | WorkspaceSessionScope]): What the credential allows, which may be less than the caller holds.
                Requests do not accept it.
            workspace_id (str): Workspace the session is for.
    """

    credential: str = _attrs_field(repr=False)
    endpoint: str
    expires_at: datetime.datetime
    generation: int
    id: str
    max_request_body_bytes: int
    scopes: list[str | WorkspaceSessionScope]
    workspace_id: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        credential = self.credential

        endpoint = self.endpoint

        expires_at = self.expires_at.isoformat()

        generation = self.generation

        id = self.id

        max_request_body_bytes = self.max_request_body_bytes

        scopes = []
        for scopes_item_data in self.scopes:
            scopes_item: str
            if isinstance(scopes_item_data, str):
                scopes_item = scopes_item_data
            else:
                scopes_item = scopes_item_data
            scopes.append(scopes_item)

        workspace_id = self.workspace_id

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "credential": credential,
                "endpoint": endpoint,
                "expires_at": expires_at,
                "generation": generation,
                "id": id,
                "max_request_body_bytes": max_request_body_bytes,
                "scopes": scopes,
                "workspace_id": workspace_id,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        credential = d.pop("credential")

        endpoint = d.pop("endpoint")

        expires_at = datetime.datetime.fromisoformat(d.pop("expires_at"))

        generation = d.pop("generation")

        id = d.pop("id")

        max_request_body_bytes = d.pop("max_request_body_bytes")

        scopes = []
        _scopes = d.pop("scopes")
        for scopes_item_data in _scopes:

            def _parse_scopes_item(data: object) -> str | WorkspaceSessionScope:
                try:
                    if not isinstance(data, str):
                        raise TypeError()
                    scopes_item_type_0 = check_workspace_session_scope(data)

                    return scopes_item_type_0
                except (TypeError, ValueError, AttributeError, KeyError):
                    pass
                return cast(str | WorkspaceSessionScope, data)

            scopes_item = _parse_scopes_item(scopes_item_data)

            scopes.append(scopes_item)

        workspace_id = d.pop("workspace_id")

        workspace_session = cls(
            credential=credential,
            endpoint=endpoint,
            expires_at=expires_at,
            generation=generation,
            id=id,
            max_request_body_bytes=max_request_body_bytes,
            scopes=scopes,
            workspace_id=workspace_id,
        )

        workspace_session.additional_properties = d
        return workspace_session

    @property
    def additional_keys(self) -> list[str]:
        return list(self.additional_properties.keys())

    def __getitem__(self, key: str) -> Any:
        return self.additional_properties[key]

    def __setitem__(self, key: str, value: Any) -> None:
        self.additional_properties[key] = value

    def __delitem__(self, key: str) -> None:
        del self.additional_properties[key]

    def __contains__(self, key: str) -> bool:
        return key in self.additional_properties
