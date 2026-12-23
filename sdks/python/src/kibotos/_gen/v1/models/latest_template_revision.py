from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.template_revision_status import (
    TemplateRevisionStatus,
    check_template_revision_status,
)

T = TypeVar("T", bound="LatestTemplateRevision")


@_attrs_define(kw_only=True)
class LatestTemplateRevision:
    """The most recent revision of a template.

    Attributes:
        id (str): Identifier of the revision.
        status (str | TemplateRevisionStatus):
    """

    id: str
    status: str | TemplateRevisionStatus
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        id = self.id

        status: str
        if isinstance(self.status, str):
            status = self.status
        else:
            status = self.status

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "id": id,
                "status": status,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        id = d.pop("id")

        def _parse_status(data: object) -> str | TemplateRevisionStatus:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                status_type_0 = check_template_revision_status(data)

                return status_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(str | TemplateRevisionStatus, data)

        status = _parse_status(d.pop("status"))

        latest_template_revision = cls(
            id=id,
            status=status,
        )

        latest_template_revision.additional_properties = d
        return latest_template_revision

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
