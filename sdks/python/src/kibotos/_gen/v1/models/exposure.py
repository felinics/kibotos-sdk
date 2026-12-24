from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.exposure_status import ExposureStatus, check_exposure_status

T = TypeVar("T", bound="Exposure")


@_attrs_define(kw_only=True)
class Exposure:
    """A public HTTPS address for a TCP port in a workspace. Anyone who has the address can use it.

    Attributes:
        created_at (datetime.datetime): When the exposure was created.
        expires_at (datetime.datetime): When the exposure expires. It cannot be extended; create a new one instead.
        id (str): Identifier of the exposure. Example: exp_01jd8k3m9qv7x2n4p6r8t0w2y6.
        port (int): TCP port in the workspace that receives the requests. Example: 8080.
        revoked_at (datetime.datetime | None): When the exposure was revoked or expired. Null while it is active.
        status (ExposureStatus | str):
        url (str): Public HTTPS address. Example: https://k7x2n4p6r8t0w2y6.kibo.run.
        workspace_id (str): Workspace the exposure belongs to. Example: wks_01jd8k3m9qv7x2n4p6r8t0w2y4.
    """

    created_at: datetime.datetime
    expires_at: datetime.datetime
    id: str
    port: int
    status: ExposureStatus | str
    url: str
    workspace_id: str
    revoked_at: datetime.datetime | None = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        created_at = self.created_at.isoformat()

        expires_at = self.expires_at.isoformat()

        id = self.id

        port = self.port

        revoked_at: None | str
        if isinstance(self.revoked_at, datetime.datetime):
            revoked_at = self.revoked_at.isoformat()
        else:
            revoked_at = self.revoked_at

        status: str
        if isinstance(self.status, str):
            status = self.status
        else:
            status = self.status

        url = self.url

        workspace_id = self.workspace_id

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "created_at": created_at,
                "expires_at": expires_at,
                "id": id,
                "port": port,
                "status": status,
                "url": url,
                "workspace_id": workspace_id,
            }
        )
        if revoked_at is not None:
            field_dict["revoked_at"] = revoked_at

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        created_at = datetime.datetime.fromisoformat(d.pop("created_at"))

        expires_at = datetime.datetime.fromisoformat(d.pop("expires_at"))

        id = d.pop("id")

        port = d.pop("port")

        def _parse_revoked_at(data: object) -> datetime.datetime | None:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                revoked_at_type_0 = datetime.datetime.fromisoformat(data)

                return revoked_at_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(datetime.datetime | None, data)

        revoked_at = _parse_revoked_at(d.pop("revoked_at", None))

        def _parse_status(data: object) -> ExposureStatus | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                status_type_0 = check_exposure_status(data)

                return status_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(ExposureStatus | str, data)

        status = _parse_status(d.pop("status"))

        url = d.pop("url")

        workspace_id = d.pop("workspace_id")

        exposure = cls(
            created_at=created_at,
            expires_at=expires_at,
            id=id,
            port=port,
            revoked_at=revoked_at,
            status=status,
            url=url,
            workspace_id=workspace_id,
        )

        exposure.additional_properties = d
        return exposure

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
