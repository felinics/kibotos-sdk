from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="CreatePackRevisionRequest")


@_attrs_define(kw_only=True)
class CreatePackRevisionRequest:
    """Describes a new revision of a Pack. Push the image first.

    Attributes:
        description (None | str): New description of the Pack, at most 1024 characters. Omit it or leave it empty to
            keep the current one.
        digest (str): Digest of the pushed image manifest or index, as `sha256:` and 64 lowercase hexadecimal digits.
        display_name (None | str): New name of the Pack, at most 63 characters. Omit it or leave it empty to keep the
            current one.
        repository (str): Path of the image repository in the zone's registry, as `<repository_prefix>/<repository>`
            from the registry credential.
        tags (list[str] | None): Tags to point at the new revision. `latest` is added when the Pack does not have it
            yet.
    """

    digest: str
    repository: str
    description: None | str = None
    display_name: None | str = None
    tags: list[str] | None = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        description: None | str
        description = self.description

        digest = self.digest

        display_name: None | str
        display_name = self.display_name

        repository = self.repository

        tags: list[str] | None
        if isinstance(self.tags, list):
            tags = self.tags

        else:
            tags = self.tags

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "digest": digest,
                "repository": repository,
            }
        )
        if description is not None:
            field_dict["description"] = description
        if display_name is not None:
            field_dict["display_name"] = display_name
        if tags is not None:
            field_dict["tags"] = tags

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_description(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        description = _parse_description(d.pop("description", None))

        digest = d.pop("digest")

        def _parse_display_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        display_name = _parse_display_name(d.pop("display_name", None))

        repository = d.pop("repository")

        def _parse_tags(data: object) -> list[str] | None:
            if data is None:
                return data
            try:
                if not isinstance(data, list):
                    raise TypeError()
                tags_type_0 = cast(list[str], data)

                return tags_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(list[str] | None, data)

        tags = _parse_tags(d.pop("tags", None))

        create_pack_revision_request = cls(
            description=description,
            digest=digest,
            display_name=display_name,
            repository=repository,
            tags=tags,
        )

        create_pack_revision_request.additional_properties = d
        return create_pack_revision_request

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
