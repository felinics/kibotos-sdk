from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.api_error_body_details import APIErrorBodyDetails


T = TypeVar("T", bound="APIErrorBody")


@_attrs_define(kw_only=True)
class APIErrorBody:
    """
    Attributes:
        code (str):  Example: invalid_state.
        details (APIErrorBodyDetails):
        message (str):  Example: Human-readable message.
        request_id (str):  Example: req_01jd8k3m9qv7x2n4p6r8t0w2y7.
        retryable (bool):  Example: False.
        status (int):  Example: 409.
    """

    code: str
    details: APIErrorBodyDetails
    message: str
    request_id: str
    retryable: bool
    status: int
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        code = self.code

        details = self.details.to_dict()

        message = self.message

        request_id = self.request_id

        retryable = self.retryable

        status = self.status

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "code": code,
                "details": details,
                "message": message,
                "request_id": request_id,
                "retryable": retryable,
                "status": status,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.api_error_body_details import APIErrorBodyDetails  # noqa: PLC0415

        d = dict(src_dict)
        code = d.pop("code")

        details = APIErrorBodyDetails.from_dict(d.pop("details"))

        message = d.pop("message")

        request_id = d.pop("request_id")

        retryable = d.pop("retryable")

        status = d.pop("status")

        api_error_body = cls(
            code=code,
            details=details,
            message=message,
            request_id=request_id,
            retryable=retryable,
            status=status,
        )

        api_error_body.additional_properties = d
        return api_error_body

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
