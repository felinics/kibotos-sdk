from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.guest_account_unavailable_reason import (
    GuestAccountUnavailableReason,
    check_guest_account_unavailable_reason,
)

T = TypeVar("T", bound="GuestDefaultAccount")


@_attrs_define(kw_only=True)
class GuestDefaultAccount:
    """
    Attributes:
        available (bool):
        name (str):
        unavailable_reason (GuestAccountUnavailableReason | None | str):
    """

    available: bool
    name: str
    unavailable_reason: GuestAccountUnavailableReason | None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        available = self.available

        name = self.name

        unavailable_reason: None | str
        if isinstance(self.unavailable_reason, str):
            unavailable_reason = self.unavailable_reason
        else:
            unavailable_reason = self.unavailable_reason

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "available": available,
                "name": name,
            }
        )
        if unavailable_reason is not None:
            field_dict["unavailable_reason"] = unavailable_reason

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        available = d.pop("available")

        name = d.pop("name")

        def _parse_unavailable_reason(data: object) -> GuestAccountUnavailableReason | None | str:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                unavailable_reason_type_0_type_0 = check_guest_account_unavailable_reason(data)

                return unavailable_reason_type_0_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(GuestAccountUnavailableReason | None | str, data)

        unavailable_reason = _parse_unavailable_reason(d.pop("unavailable_reason", None))

        guest_default_account = cls(
            available=available,
            name=name,
            unavailable_reason=unavailable_reason,
        )

        guest_default_account.additional_properties = d
        return guest_default_account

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
