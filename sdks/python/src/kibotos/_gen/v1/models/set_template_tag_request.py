from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="SetTemplateTagRequest")


@_attrs_define(kw_only=True)
class SetTemplateTagRequest:
    """Points a template tag at a revision. Send exactly one of `expected_revision` and `expect_absent: true`.

    Attributes:
        expect_absent (bool | None): Set to true when the tag must not exist yet. It cannot be combined with
            `expected_revision`.
        expected_revision (None | str): Revision the tag points to now. The request fails with `409 conflict` when it
            points elsewhere. Required unless `expect_absent` is true.
        revision (str): Revision the tag should point to. It must be selectable.
    """

    revision: str
    expect_absent: bool | None = None
    expected_revision: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        expect_absent: bool | None
        expect_absent = self.expect_absent

        expected_revision: None | str
        expected_revision = self.expected_revision

        revision = self.revision

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "revision": revision,
            }
        )
        if expect_absent is not None:
            field_dict["expect_absent"] = expect_absent
        if expected_revision is not None:
            field_dict["expected_revision"] = expected_revision

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_expect_absent(data: object) -> bool | None:
            if data is None:
                return data
            return cast(bool | None, data)

        expect_absent = _parse_expect_absent(d.pop("expect_absent", None))

        def _parse_expected_revision(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        expected_revision = _parse_expected_revision(d.pop("expected_revision", None))

        revision = d.pop("revision")

        set_template_tag_request = cls(
            expect_absent=expect_absent,
            expected_revision=expected_revision,
            revision=revision,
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
