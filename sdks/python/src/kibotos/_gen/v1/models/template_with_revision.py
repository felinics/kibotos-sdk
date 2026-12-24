from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.catalog_owner import CatalogOwner, check_catalog_owner

if TYPE_CHECKING:
    from ..models.latest_template_revision import LatestTemplateRevision
    from ..models.template_revision import TemplateRevision
    from ..models.template_with_revision_tags import TemplateWithRevisionTags


T = TypeVar("T", bound="TemplateWithRevision")


@_attrs_define(kw_only=True)
class TemplateWithRevision:
    """A new template together with its first revision.

    Attributes:
        created_at (datetime.datetime | None): When the revision of the `latest` tag, or without that tag the newest
            revision, was published: the earliest time across `zones`. Null when there is no revision.
        default_revision (None | str): Same as the `latest` tag, but null when there is no such tag or its revision
            cannot be selected. Kept for existing clients; read `tags` instead. Example: r42.
        description (None | str): What the template is for. Null when there is no description.
        display_name (str): Name to show to people. Example: Python 3.12.
        id (str): Identifier of the template. Example: python-3.12.
        latest_revision (LatestTemplateRevision | None): Always null at present. List the revisions of the template
            instead.
        owner (CatalogOwner | str):
        revision (TemplateRevision): One immutable version of a template.
        tags (TemplateWithRevisionTags): Tags of the template, each with the revision it points to. A workspace uses
            `latest` when it names neither a tag nor a revision.
        updated_at (datetime.datetime | None): Like `created_at`, but the latest time across `zones`. Null when there is
            no revision.
        zone (None | str): Zone of an organization template. Null for a platform template, which `zones` places.
        zones (list[str]): Zones that have the template. A platform template takes its name, description and tags from
            the first one.
    """

    display_name: str
    id: str
    owner: CatalogOwner | str
    revision: TemplateRevision
    tags: TemplateWithRevisionTags
    zones: list[str]
    created_at: datetime.datetime | None = None
    default_revision: None | str = None
    description: None | str = None
    latest_revision: LatestTemplateRevision | None = None
    updated_at: datetime.datetime | None = None
    zone: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.latest_template_revision import (
            LatestTemplateRevision,  # noqa: PLC0415
        )

        created_at: None | str
        if isinstance(self.created_at, datetime.datetime):
            created_at = self.created_at.isoformat()
        else:
            created_at = self.created_at

        default_revision: None | str
        default_revision = self.default_revision

        description: None | str
        description = self.description

        display_name = self.display_name

        id = self.id

        latest_revision: dict[str, Any] | None
        if isinstance(self.latest_revision, LatestTemplateRevision):
            latest_revision = self.latest_revision.to_dict()
        else:
            latest_revision = self.latest_revision

        owner: str
        if isinstance(self.owner, str):
            owner = self.owner
        else:
            owner = self.owner

        revision = self.revision.to_dict()

        tags = self.tags.to_dict()

        updated_at: None | str
        if isinstance(self.updated_at, datetime.datetime):
            updated_at = self.updated_at.isoformat()
        else:
            updated_at = self.updated_at

        zone: None | str
        zone = self.zone

        zones = self.zones

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "display_name": display_name,
                "id": id,
                "owner": owner,
                "revision": revision,
                "tags": tags,
                "zones": zones,
            }
        )
        if created_at is not None:
            field_dict["created_at"] = created_at
        if default_revision is not None:
            field_dict["default_revision"] = default_revision
        if description is not None:
            field_dict["description"] = description
        if latest_revision is not None:
            field_dict["latest_revision"] = latest_revision
        if updated_at is not None:
            field_dict["updated_at"] = updated_at
        if zone is not None:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.latest_template_revision import (
            LatestTemplateRevision,  # noqa: PLC0415
        )
        from ..models.template_revision import TemplateRevision  # noqa: PLC0415
        from ..models.template_with_revision_tags import (
            TemplateWithRevisionTags,  # noqa: PLC0415
        )

        d = dict(src_dict)

        def _parse_created_at(data: object) -> datetime.datetime | None:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                created_at_type_0 = datetime.datetime.fromisoformat(data)

                return created_at_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(datetime.datetime | None, data)

        created_at = _parse_created_at(d.pop("created_at", None))

        def _parse_default_revision(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        default_revision = _parse_default_revision(d.pop("default_revision", None))

        def _parse_description(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        description = _parse_description(d.pop("description", None))

        display_name = d.pop("display_name")

        id = d.pop("id")

        def _parse_latest_revision(data: object) -> LatestTemplateRevision | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                latest_revision_type_0 = LatestTemplateRevision.from_dict(data)

                return latest_revision_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(LatestTemplateRevision | None, data)

        latest_revision = _parse_latest_revision(d.pop("latest_revision", None))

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

        revision = TemplateRevision.from_dict(d.pop("revision"))

        tags = TemplateWithRevisionTags.from_dict(d.pop("tags"))

        def _parse_updated_at(data: object) -> datetime.datetime | None:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                updated_at_type_0 = datetime.datetime.fromisoformat(data)

                return updated_at_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(datetime.datetime | None, data)

        updated_at = _parse_updated_at(d.pop("updated_at", None))

        def _parse_zone(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        zone = _parse_zone(d.pop("zone", None))

        zones = cast(list[str], d.pop("zones"))

        template_with_revision = cls(
            created_at=created_at,
            default_revision=default_revision,
            description=description,
            display_name=display_name,
            id=id,
            latest_revision=latest_revision,
            owner=owner,
            revision=revision,
            tags=tags,
            updated_at=updated_at,
            zone=zone,
            zones=zones,
        )

        template_with_revision.additional_properties = d
        return template_with_revision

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
