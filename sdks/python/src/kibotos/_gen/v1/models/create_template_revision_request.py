from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="CreateTemplateRevisionRequest")


@_attrs_define(kw_only=True)
class CreateTemplateRevisionRequest:
    """Describes a new revision of a template. Push the image first.

    Attributes:
        description (None | str): New description of the template, at most 1024 characters. Omit it or leave it empty to
            keep the current one.
        digest (str): Digest of the pushed image manifest or index, as `sha256:` and 64 lowercase hexadecimal digits.
        display_name (None | str): New name of the template, at most 63 characters. Omit it or leave it empty to keep
            the current one.
        repository (str): Path of the image repository in the zone's registry, as `<repository_prefix>/<repository>`
            from the registry credential.
        shell (None | str): Absolute path of the shell that runs commands. Defaults to `/bin/sh`.
        tags (list[str] | None): Tags to point at the new revision. `latest` is added when the template does not have it
            yet.
        user (None | str): Account that processes run as. Defaults to the `User` of the image, which must then name an
            account other than root.
    """

    digest: str
    repository: str
    description: None | str = None
    display_name: None | str = None
    shell: None | str = None
    tags: list[str] | None = None
    user: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        description: None | str
        description = self.description

        digest = self.digest

        display_name: None | str
        display_name = self.display_name

        repository = self.repository

        shell: None | str
        shell = self.shell

        tags: list[str] | None
        if isinstance(self.tags, list):
            tags = self.tags

        else:
            tags = self.tags

        user: None | str
        user = self.user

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
        if shell is not None:
            field_dict["shell"] = shell
        if tags is not None:
            field_dict["tags"] = tags
        if user is not None:
            field_dict["user"] = user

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

        def _parse_shell(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        shell = _parse_shell(d.pop("shell", None))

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

        def _parse_user(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        user = _parse_user(d.pop("user", None))

        create_template_revision_request = cls(
            description=description,
            digest=digest,
            display_name=display_name,
            repository=repository,
            shell=shell,
            tags=tags,
            user=user,
        )

        create_template_revision_request.additional_properties = d
        return create_template_revision_request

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
