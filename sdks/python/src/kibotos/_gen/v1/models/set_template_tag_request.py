from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

T = TypeVar("T", bound="SetTemplateTagRequest")


@_attrs_define
class SetTemplateTagRequest:
    """Points a template tag at a revision. Send exactly one of `expected_revision` and `expect_absent: true`.

    Attributes:
        revision (str): Revision the tag should point to. It must be selectable.
        expect_absent (bool | Unset): Set to true when the tag must not exist yet. It cannot be combined with
            `expected_revision`.
        expected_revision (str | Unset): Revision the tag points to now. The request fails with `409 conflict` when it
            points elsewhere. Required unless `expect_absent` is true.
    """

    revision: str
    expect_absent: bool | Unset = UNSET
    expected_revision: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        revision = self.revision

        expect_absent = self.expect_absent

        expected_revision = self.expected_revision

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "revision": revision,
            }
        )
        if expect_absent is not UNSET:
            field_dict["expect_absent"] = expect_absent
        if expected_revision is not UNSET:
            field_dict["expected_revision"] = expected_revision

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        revision = d.pop("revision")

        expect_absent = d.pop("expect_absent", UNSET)

        expected_revision = d.pop("expected_revision", UNSET)

        set_template_tag_request = cls(
            revision=revision,
            expect_absent=expect_absent,
            expected_revision=expected_revision,
        )

        set_template_tag_request.additional_properties = d
        return set_template_tag_request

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
