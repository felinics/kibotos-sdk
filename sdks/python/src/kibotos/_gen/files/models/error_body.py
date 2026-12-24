from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.error_body_code_type_0 import (
    ErrorBodyCodeType0,
    check_error_body_code_type_0,
)

if TYPE_CHECKING:
    from ..models.error_detail import ErrorDetail


T = TypeVar("T", bound="ErrorBody")


@_attrs_define(kw_only=True)
class ErrorBody:
    """The body of every error response that has one, with
    `Content-Type: application/json`.

    The HTTP status follows `code`:

    - 400: `invalid_argument`
    - 401: `unauthenticated`
    - 403: `permission_denied`
    - 404: `not_found`
    - 405: `unimplemented`
    - 409: `already_exists`, `failed_precondition`, `aborted`
    - 413: `resource_exhausted`
    - 499: `canceled`
    - 500: `unknown`, `out_of_range`, `internal`, `data_loss`
    - 503: `unavailable`
    - 504: `deadline_exceeded`

    The exceptions are 415 for an upload request with a content
    coding or the wrong media type (`invalid_argument`), 416 for an
    unsatisfiable range (`invalid_argument`), and 429 for a transfer
    beyond the number a Workspace may have at once
    (`resource_exhausted`).

        Attributes:
            code (ErrorBodyCodeType0 | str):
            detail (ErrorDetail): The `kibotos.ctrl.v1.ErrorDetail` of the error in protobuf JSON with
                the field names of the proto file, as the protobuf descriptor set
                defines it. Fields at their default value are omitted, so
                `retryable` is absent when false, and the object may be empty.
                These endpoints set only the fields listed here; ignore unknown
                fields.
    """

    code: ErrorBodyCodeType0 | str
    detail: ErrorDetail
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        code: str
        if isinstance(self.code, str):
            code = self.code
        else:
            code = self.code

        detail = self.detail.to_dict()

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "code": code,
                "detail": detail,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.error_detail import ErrorDetail  # noqa: PLC0415

        d = dict(src_dict)

        def _parse_code(data: object) -> ErrorBodyCodeType0 | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                code_type_0 = check_error_body_code_type_0(data)

                return code_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(ErrorBodyCodeType0 | str, data)

        code = _parse_code(d.pop("code"))

        detail = ErrorDetail.from_dict(d.pop("detail"))

        error_body = cls(
            code=code,
            detail=detail,
        )

        error_body.additional_properties = d
        return error_body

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
