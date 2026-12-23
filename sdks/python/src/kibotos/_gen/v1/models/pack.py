from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.catalog_owner import CatalogOwner, check_catalog_owner

if TYPE_CHECKING:
    from ..models.pack_tags import PackTags


T = TypeVar("T", bound="Pack")


@_attrs_define(kw_only=True)
class Pack:
    """
    Attributes:
        architecture (str):
        architectures (list[str]):
        default_revision (str):
        description (str):
        display_name (str):
        guest_requirements (list[str]):
        id (str):
        owner (CatalogOwner | str):
        provided_capabilities (list[str]):
        published_at (datetime.datetime):
        tags (PackTags):
        version (str):
        zones (list[str]):
    """

    architecture: str
    architectures: list[str]
    default_revision: str
    description: str
    display_name: str
    guest_requirements: list[str]
    id: str
    owner: CatalogOwner | str
    provided_capabilities: list[str]
    published_at: datetime.datetime
    tags: PackTags
    version: str
    zones: list[str]
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        architecture = self.architecture

        architectures = self.architectures

        default_revision = self.default_revision

        description = self.description

        display_name = self.display_name

        guest_requirements = self.guest_requirements

        id = self.id

        owner: str
        if isinstance(self.owner, str):
            owner = self.owner
        else:
            owner = self.owner

        provided_capabilities = self.provided_capabilities

        published_at = self.published_at.isoformat()

        tags = self.tags.to_dict()

        version = self.version

        zones = self.zones

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "architecture": architecture,
                "architectures": architectures,
                "default_revision": default_revision,
                "description": description,
                "display_name": display_name,
                "guest_requirements": guest_requirements,
                "id": id,
                "owner": owner,
                "provided_capabilities": provided_capabilities,
                "published_at": published_at,
                "tags": tags,
                "version": version,
                "zones": zones,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.pack_tags import PackTags  # noqa: PLC0415

        d = dict(src_dict)
        architecture = d.pop("architecture")

        architectures = cast(list[str], d.pop("architectures"))

        default_revision = d.pop("default_revision")

        description = d.pop("description")

        display_name = d.pop("display_name")

        guest_requirements = cast(list[str], d.pop("guest_requirements"))

        id = d.pop("id")

        def _parse_owner(data: object) -> CatalogOwner | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                owner_type_0 = check_catalog_owner(data)

                return owner_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(CatalogOwner | str, data)

        owner = _parse_owner(d.pop("owner"))

        provided_capabilities = cast(list[str], d.pop("provided_capabilities"))

        published_at = datetime.datetime.fromisoformat(d.pop("published_at"))

        tags = PackTags.from_dict(d.pop("tags"))

        version = d.pop("version")

        zones = cast(list[str], d.pop("zones"))

        pack = cls(
            architecture=architecture,
            architectures=architectures,
            default_revision=default_revision,
            description=description,
            display_name=display_name,
            guest_requirements=guest_requirements,
            id=id,
            owner=owner,
            provided_capabilities=provided_capabilities,
            published_at=published_at,
            tags=tags,
            version=version,
            zones=zones,
        )

        pack.additional_properties = d
        return pack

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
