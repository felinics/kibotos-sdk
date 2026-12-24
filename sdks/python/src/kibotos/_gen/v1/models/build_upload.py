from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="BuildUpload")


@_attrs_define(kw_only=True)
class BuildUpload:
    """Where to upload the archive of a build. Send it as the body of a PUT request to `url`, with the header
    `Authorization: Bearer <credential>`. Any HTTP client can do that, for example `curl -T`.

        Attributes:
            credential (str): Bearer credential of the upload. Send it to the origin of `url` only and do not follow
                redirects.
            expires_at (datetime.datetime): When the credential stops working. Request another one to continue a resumable
                upload after that.
            max_request_body_bytes (int): Largest request body `url` accepts, in bytes. Send a larger archive as a resumable
                upload in smaller parts. 0 means no limit there.
            url (str): URL to send the archive to. For a resumable upload, create it with a POST to the same URL.
    """

    credential: str = _attrs_field(repr=False)
    expires_at: datetime.datetime
    max_request_body_bytes: int
    url: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        credential = self.credential

        expires_at = self.expires_at.isoformat()

        max_request_body_bytes = self.max_request_body_bytes

        url = self.url

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "credential": credential,
                "expires_at": expires_at,
                "max_request_body_bytes": max_request_body_bytes,
                "url": url,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        credential = d.pop("credential")

        expires_at = datetime.datetime.fromisoformat(d.pop("expires_at"))

        max_request_body_bytes = d.pop("max_request_body_bytes")

        url = d.pop("url")

        build_upload = cls(
            credential=credential,
            expires_at=expires_at,
            max_request_body_bytes=max_request_body_bytes,
            url=url,
        )

        build_upload.additional_properties = d
        return build_upload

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
