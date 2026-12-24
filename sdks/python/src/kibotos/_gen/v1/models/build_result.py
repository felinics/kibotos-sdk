from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.build_base_image import BuildBaseImage


T = TypeVar("T", bound="BuildResult")


@_attrs_define(kw_only=True)
class BuildResult:
    """What a build registered.

    Attributes:
        base_images (list[BuildBaseImage]): Images the build started from.
        id (str): ID of the template or Pack. Example: tpl_01jd8k3m9qv7x2n4p6r8t0w2y5.
        revision (str): Revision the build registered. Example: tmplrev-01jd8k3m9qv7x2n4p6r8t0w2y6.
    """

    base_images: list[BuildBaseImage]
    id: str
    revision: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        base_images = []
        for base_images_item_data in self.base_images:
            base_images_item = base_images_item_data.to_dict()
            base_images.append(base_images_item)

        id = self.id

        revision = self.revision

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "base_images": base_images,
                "id": id,
                "revision": revision,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.build_base_image import BuildBaseImage  # noqa: PLC0415

        d = dict(src_dict)
        base_images = []
        _base_images = d.pop("base_images")
        for base_images_item_data in _base_images:
            base_images_item = BuildBaseImage.from_dict(base_images_item_data)

            base_images.append(base_images_item)

        id = d.pop("id")

        revision = d.pop("revision")

        build_result = cls(
            base_images=base_images,
            id=id,
            revision=revision,
        )

        build_result.additional_properties = d
        return build_result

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
