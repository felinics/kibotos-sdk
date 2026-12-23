from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.build_kind import BuildKind, check_build_kind

if TYPE_CHECKING:
    from ..models.build_registry_login_input import BuildRegistryLoginInput
    from ..models.build_source_input import BuildSourceInput
    from ..models.create_build_request_secrets_type_0 import (
        CreateBuildRequestSecretsType0,
    )
    from ..models.workspace_resources_input import WorkspaceResourcesInput


T = TypeVar("T", bound="CreateBuildRequest")


@_attrs_define(kw_only=True)
class CreateBuildRequest:
    """What to build and where the content comes from.

    Attributes:
        add_user (bool | None): Whether to add the account `user` to an image that would run as root, which a template
            cannot. An image that names another account is left as it is. Only for a template.
        builder_resources (None | WorkspaceResourcesInput): Resources of the workspace the build runs in. Defaults to 2
            vCPUs, 3072 MiB of memory and 16384 MiB of disk. A large image needs more disk.
        description (None | str): Description of the template or Pack. Required for a new one. With `revision_of`, omit
            it to keep the current one. Example: Runs my app.
        display_name (None | str): Display name of the template or Pack. Required for a new one. With `revision_of`,
            omit it to keep the current one. Example: My app.
        kind (BuildKind | str):
        registry_logins (list[BuildRegistryLoginInput] | None): Up to 16 accounts of private registries that images are
            pulled from. They are erased when the build ends.
        revision_of (None | str): ID of a template or Pack of the organization that gets a new revision. Omit it to
            create a new template or Pack. Example: tpl_01jd8k3m9qv7x2n4p6r8t0w2y5.
        secrets (CreateBuildRequestSecretsType0 | None): Secret values, by name, available to `RUN
            --mount=type=secret,id=NAME`. A value has at least 4 characters. Values are never returned, are masked in the
            log and are erased when the build ends.
        shell (None | str): Absolute path of the shell of the template. Defaults to `/bin/sh`. Only for a template.
            Example: /bin/bash.
        source (BuildSourceInput): Where the content of a build comes from. With `archive`, upload a tar archive that
            contains a Containerfile, then start the build. With `image`, an existing image is converted and the build
            starts by itself.
        tags (list[str] | None): Up to 16 tags that move to the new revision once it is registered. The first revision
            of a template or Pack always gets the tag `latest`. Example: ['latest'].
        user (None | str): Account processes run as in the template. Defaults to the account the image names. An image
            that would run as root needs `add_user` even if you set this. Only for a template. Example: user.
        zone (None | str): Zone where the template or Pack is created. Defaults to the default zone of the organization,
            or to the zone of `revision_of`. Example: global-1.
    """

    kind: BuildKind | str
    source: BuildSourceInput
    add_user: bool | None = None
    builder_resources: None | WorkspaceResourcesInput = None
    description: None | str = None
    display_name: None | str = None
    registry_logins: list[BuildRegistryLoginInput] | None = None
    revision_of: None | str = None
    secrets: CreateBuildRequestSecretsType0 | None = None
    shell: None | str = None
    tags: list[str] | None = None
    user: None | str = None
    zone: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.create_build_request_secrets_type_0 import (
            CreateBuildRequestSecretsType0,  # noqa: PLC0415
        )
        from ..models.workspace_resources_input import (
            WorkspaceResourcesInput,  # noqa: PLC0415
        )

        add_user: bool | None
        add_user = self.add_user

        builder_resources: dict[str, Any] | None
        if isinstance(self.builder_resources, WorkspaceResourcesInput):
            builder_resources = self.builder_resources.to_dict()
        else:
            builder_resources = self.builder_resources

        description: None | str
        description = self.description

        display_name: None | str
        display_name = self.display_name

        kind: str
        if isinstance(self.kind, str):
            kind = self.kind
        else:
            kind = self.kind

        registry_logins: list[dict[str, Any]] | None
        if isinstance(self.registry_logins, list):
            registry_logins = []
            for registry_logins_type_0_item_data in self.registry_logins:
                registry_logins_type_0_item = registry_logins_type_0_item_data.to_dict()
                registry_logins.append(registry_logins_type_0_item)

        else:
            registry_logins = self.registry_logins

        revision_of: None | str
        revision_of = self.revision_of

        secrets: dict[str, Any] | None
        if isinstance(self.secrets, CreateBuildRequestSecretsType0):
            secrets = self.secrets.to_dict()
        else:
            secrets = self.secrets

        shell: None | str
        shell = self.shell

        source = self.source.to_dict()

        tags: list[str] | None
        if isinstance(self.tags, list):
            tags = self.tags

        else:
            tags = self.tags

        user: None | str
        user = self.user

        zone: None | str
        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "kind": kind,
                "source": source,
            }
        )
        if add_user is not None:
            field_dict["add_user"] = add_user
        if builder_resources is not None:
            field_dict["builder_resources"] = builder_resources
        if description is not None:
            field_dict["description"] = description
        if display_name is not None:
            field_dict["display_name"] = display_name
        if registry_logins is not None:
            field_dict["registry_logins"] = registry_logins
        if revision_of is not None:
            field_dict["revision_of"] = revision_of
        if secrets is not None:
            field_dict["secrets"] = secrets
        if shell is not None:
            field_dict["shell"] = shell
        if tags is not None:
            field_dict["tags"] = tags
        if user is not None:
            field_dict["user"] = user
        if zone is not None:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.build_registry_login_input import (
            BuildRegistryLoginInput,  # noqa: PLC0415
        )
        from ..models.build_source_input import BuildSourceInput  # noqa: PLC0415
        from ..models.create_build_request_secrets_type_0 import (
            CreateBuildRequestSecretsType0,  # noqa: PLC0415
        )
        from ..models.workspace_resources_input import (
            WorkspaceResourcesInput,  # noqa: PLC0415
        )

        d = dict(src_dict)

        def _parse_add_user(data: object) -> bool | None:
            if data is None:
                return data
            return cast(bool | None, data)

        add_user = _parse_add_user(d.pop("add_user", None))

        def _parse_builder_resources(data: object) -> None | WorkspaceResourcesInput:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                builder_resources_type_0 = WorkspaceResourcesInput.from_dict(data)

                return builder_resources_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | WorkspaceResourcesInput, data)

        builder_resources = _parse_builder_resources(d.pop("builder_resources", None))

        def _parse_description(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        description = _parse_description(d.pop("description", None))

        def _parse_display_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        display_name = _parse_display_name(d.pop("display_name", None))

        def _parse_kind(data: object) -> BuildKind | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                kind_type_0 = check_build_kind(data)

                return kind_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(BuildKind | str, data)

        kind = _parse_kind(d.pop("kind"))

        def _parse_registry_logins(
            data: object,
        ) -> list[BuildRegistryLoginInput] | None:
            if data is None:
                return data
            try:
                if not isinstance(data, list):
                    raise TypeError()
                registry_logins_type_0 = []
                _registry_logins_type_0 = data
                for registry_logins_type_0_item_data in _registry_logins_type_0:
                    registry_logins_type_0_item = BuildRegistryLoginInput.from_dict(
                        registry_logins_type_0_item_data
                    )

                    registry_logins_type_0.append(registry_logins_type_0_item)

                return registry_logins_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(list[BuildRegistryLoginInput] | None, data)

        registry_logins = _parse_registry_logins(d.pop("registry_logins", None))

        def _parse_revision_of(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        revision_of = _parse_revision_of(d.pop("revision_of", None))

        def _parse_secrets(data: object) -> CreateBuildRequestSecretsType0 | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                secrets_type_0 = CreateBuildRequestSecretsType0.from_dict(data)

                return secrets_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(CreateBuildRequestSecretsType0 | None, data)

        secrets = _parse_secrets(d.pop("secrets", None))

        def _parse_shell(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        shell = _parse_shell(d.pop("shell", None))

        source = BuildSourceInput.from_dict(d.pop("source"))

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

        def _parse_zone(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        zone = _parse_zone(d.pop("zone", None))

        create_build_request = cls(
            add_user=add_user,
            builder_resources=builder_resources,
            description=description,
            display_name=display_name,
            kind=kind,
            registry_logins=registry_logins,
            revision_of=revision_of,
            secrets=secrets,
            shell=shell,
            source=source,
            tags=tags,
            user=user,
            zone=zone,
        )

        create_build_request.additional_properties = d
        return create_build_request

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
