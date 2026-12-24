from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.build_failure_code import BuildFailureCode, check_build_failure_code

T = TypeVar("T", bound="BuildFailure")


@_attrs_define(kw_only=True)
class BuildFailure:
    """Why a build failed.

    Attributes:
        code (BuildFailureCode | str):
        message (str): Explanation of the failure. Secrets in it are masked.
        retryable (bool): True when the same build may succeed later, and false when something has to be changed first.
            Example: False.
    """

    code: BuildFailureCode | str
    message: str
    retryable: bool
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        code: str
        if isinstance(self.code, str):
            code = self.code
        else:
            code = self.code

        message = self.message

        retryable = self.retryable

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "code": code,
                "message": message,
                "retryable": retryable,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_code(data: object) -> BuildFailureCode | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                code_type_0 = check_build_failure_code(data)

                return code_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(BuildFailureCode | str, data)

        code = _parse_code(d.pop("code"))

        message = d.pop("message")

        retryable = d.pop("retryable")

        build_failure = cls(
            code=code,
            message=message,
            retryable=retryable,
        )

        build_failure.additional_properties = d
        return build_failure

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
