from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

T = TypeVar("T", bound="ErrorDetail")


@_attrs_define(kw_only=True)
class ErrorDetail:
    """The `kibotos.ctrl.v1.ErrorDetail` of the error in protobuf JSON with
    the field names of the proto file, as the protobuf descriptor set
    defines it. Fields at their default value are omitted, so
    `retryable` is absent when false, and the object may be empty.
    These endpoints set only the fields listed here; ignore unknown
    fields.

        Attributes:
            reason (str | Unset): The name of a `kibotos.ctrl.v1.FailureReason` value, such as
                `FAILURE_REASON_NOT_FOUND`.
            stage (str | Unset): The name of a `kibotos.ctrl.v1.FailureStage` value, such as
                `FAILURE_STAGE_AUTHORIZING_DATA_PLANE`, `FAILURE_STAGE_VALIDATING`,
                `FAILURE_STAGE_READING_FILE` or `FAILURE_STAGE_WRITING_FILE`.
            retryable (bool | Unset): Whether the same request can succeed later.
            message (str | Unset): A human-readable description, not meant to be parsed.
    """

    reason: str | Unset = UNSET
    stage: str | Unset = UNSET
    retryable: bool | Unset = UNSET
    message: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        reason = self.reason

        stage = self.stage

        retryable = self.retryable

        message = self.message

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update({})
        if reason is not UNSET:
            field_dict["reason"] = reason
        if stage is not UNSET:
            field_dict["stage"] = stage
        if retryable is not UNSET:
            field_dict["retryable"] = retryable
        if message is not UNSET:
            field_dict["message"] = message

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        reason = d.pop("reason", UNSET)

        stage = d.pop("stage", UNSET)

        retryable = d.pop("retryable", UNSET)

        message = d.pop("message", UNSET)

        error_detail = cls(
            reason=reason,
            stage=stage,
            retryable=retryable,
            message=message,
        )

        error_detail.additional_properties = d
        return error_detail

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
