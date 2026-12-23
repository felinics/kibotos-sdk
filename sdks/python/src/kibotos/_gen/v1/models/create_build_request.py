from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.build_kind import BuildKind, check_build_kind
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.build_registry_login_input import BuildRegistryLoginInput
    from ..models.build_source_input import BuildSourceInput
    from ..models.create_build_request_secrets import CreateBuildRequestSecrets
    from ..models.workspace_resources_input import WorkspaceResourcesInput


T = TypeVar("T", bound="CreateBuildRequest")


@_attrs_define
class CreateBuildRequest:
    """What to build and where the content comes from.

    Attributes:
        kind (BuildKind | str):
        source (BuildSourceInput): Where the content of a build comes from. With `archive`, upload a tar archive that
            contains a Containerfile, then start the build. With `image`, an existing image is converted and the build
            starts by itself.
        add_user (bool | Unset): Whether to add the account `user` to an image that would run as root, which a template
            cannot. An image that names another account is left as it is. Only for a template. Default: False.
        builder_resources (WorkspaceResourcesInput | Unset): Compute resources to set. The zone may set upper limits.
        description (str | Unset): Description of the template or Pack. Required for a new one. With `revision_of`, omit
            it to keep the current one. Example: Runs my app.
        display_name (str | Unset): Display name of the template or Pack. Required for a new one. With `revision_of`,
            omit it to keep the current one. Example: My app.
        registry_logins (list[BuildRegistryLoginInput] | Unset): Up to 16 accounts of private registries that images are
            pulled from. They are erased when the build ends.
        revision_of (str | Unset): ID of a template or Pack of the organization that gets a new revision. Omit it to
            create a new template or Pack. Example: tpl_01jd8k3m9qv7x2n4p6r8t0w2y5.
        secrets (CreateBuildRequestSecrets | Unset): Secret values, by name, available to `RUN
            --mount=type=secret,id=NAME`. A value has at least 4 characters. Values are never returned, are masked in the
            log and are erased when the build ends.
        shell (str | Unset): Absolute path of the shell of the template. Defaults to `/bin/sh`. Only for a template.
            Example: /bin/bash.
        tags (list[str] | Unset): Up to 16 tags that move to the new revision once it is registered. The first revision
            of a template or Pack always gets the tag `latest`. Example: ['latest'].
        user (str | Unset): Account processes run as in the template. Defaults to the account the image names. An image
            that would run as root needs `add_user` even if you set this. Only for a template. Example: user.
        zone (str | Unset): Zone where the template or Pack is created. Defaults to the default zone of the
            organization, or to the zone of `revision_of`. Example: global-1.
    """

    kind: BuildKind | str
    source: BuildSourceInput
    add_user: bool | Unset = False
    builder_resources: WorkspaceResourcesInput | Unset = UNSET
    description: str | Unset = UNSET
    display_name: str | Unset = UNSET
    registry_logins: list[BuildRegistryLoginInput] | Unset = UNSET
    revision_of: str | Unset = UNSET
    secrets: CreateBuildRequestSecrets | Unset = UNSET
    shell: str | Unset = UNSET
    tags: list[str] | Unset = UNSET
    user: str | Unset = UNSET
    zone: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        kind: str
        if isinstance(self.kind, str):
            kind = self.kind
        else:
            kind = self.kind

        source = self.source.to_dict()

        add_user = self.add_user

        builder_resources: dict[str, Any] | Unset = UNSET
        if not isinstance(self.builder_resources, Unset):
            builder_resources = self.builder_resources.to_dict()

        description = self.description

        display_name = self.display_name

        registry_logins: list[dict[str, Any]] | Unset = UNSET
        if not isinstance(self.registry_logins, Unset):
            registry_logins = []
            for registry_logins_item_data in self.registry_logins:
                registry_logins_item = registry_logins_item_data.to_dict()
                registry_logins.append(registry_logins_item)

        revision_of = self.revision_of

        secrets: dict[str, Any] | Unset = UNSET
        if not isinstance(self.secrets, Unset):
            secrets = self.secrets.to_dict()

        shell = self.shell

        tags: list[str] | Unset = UNSET
        if not isinstance(self.tags, Unset):
            tags = self.tags

        user = self.user

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "kind": kind,
                "source": source,
            }
        )
        if add_user is not UNSET:
            field_dict["add_user"] = add_user
        if builder_resources is not UNSET:
            field_dict["builder_resources"] = builder_resources
        if description is not UNSET:
            field_dict["description"] = description
        if display_name is not UNSET:
            field_dict["display_name"] = display_name
        if registry_logins is not UNSET:
            field_dict["registry_logins"] = registry_logins
        if revision_of is not UNSET:
            field_dict["revision_of"] = revision_of
        if secrets is not UNSET:
            field_dict["secrets"] = secrets
        if shell is not UNSET:
            field_dict["shell"] = shell
        if tags is not UNSET:
            field_dict["tags"] = tags
        if user is not UNSET:
            field_dict["user"] = user
        if zone is not UNSET:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.build_registry_login_input import BuildRegistryLoginInput  # noqa: PLC0415
        from ..models.build_source_input import BuildSourceInput  # noqa: PLC0415
        from ..models.create_build_request_secrets import CreateBuildRequestSecrets  # noqa: PLC0415
        from ..models.workspace_resources_input import WorkspaceResourcesInput  # noqa: PLC0415

        d = dict(src_dict)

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

        source = BuildSourceInput.from_dict(d.pop("source"))

        add_user = d.pop("add_user", UNSET)

        _builder_resources = d.pop("builder_resources", UNSET)
        builder_resources: WorkspaceResourcesInput | Unset
        if isinstance(_builder_resources, Unset):
            builder_resources = UNSET
        else:
            builder_resources = WorkspaceResourcesInput.from_dict(_builder_resources)

        description = d.pop("description", UNSET)

        display_name = d.pop("display_name", UNSET)

        _registry_logins = d.pop("registry_logins", UNSET)
        registry_logins: list[BuildRegistryLoginInput] | Unset = UNSET
        if _registry_logins is not UNSET:
            registry_logins = []
            for registry_logins_item_data in _registry_logins:
                registry_logins_item = BuildRegistryLoginInput.from_dict(registry_logins_item_data)

                registry_logins.append(registry_logins_item)

        revision_of = d.pop("revision_of", UNSET)

        _secrets = d.pop("secrets", UNSET)
        secrets: CreateBuildRequestSecrets | Unset
        if isinstance(_secrets, Unset):
            secrets = UNSET
        else:
            secrets = CreateBuildRequestSecrets.from_dict(_secrets)

        shell = d.pop("shell", UNSET)

        tags = cast(list[str], d.pop("tags", UNSET))

        user = d.pop("user", UNSET)

        zone = d.pop("zone", UNSET)

        create_build_request = cls(
            kind=kind,
            source=source,
            add_user=add_user,
            builder_resources=builder_resources,
            description=description,
            display_name=display_name,
            registry_logins=registry_logins,
            revision_of=revision_of,
            secrets=secrets,
            shell=shell,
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
