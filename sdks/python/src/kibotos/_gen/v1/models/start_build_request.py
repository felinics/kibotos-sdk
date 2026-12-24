from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.build_registry_login_input import BuildRegistryLoginInput
    from ..models.start_build_request_secrets_type_0 import (
        StartBuildRequestSecretsType0,
    )


T = TypeVar("T", bound="StartBuildRequest")


@_attrs_define(kw_only=True)
class StartBuildRequest:
    """What the build may use and nobody can read afterwards. Kibotos keeps it in the memory of the workspace of the build
    only, which is deleted when the build ends. Until then, it can be reached by callers with `workspaces:write`, who
    can open that workspace, and by callers who may create such a build, who can replace the archive before the build
    starts.

        Attributes:
            registry_logins (list[BuildRegistryLoginInput] | None): Up to 16 accounts of private registries that images are
                pulled from, one for each registry.
            secrets (None | StartBuildRequestSecretsType0): Up to 32 secret values, by name, available to `RUN
                --mount=type=secret,id=NAME`. A value has a line of at least 4 characters. Values are never returned. They are
                masked in the log line by line, except for lines of fewer than 4 characters. With the passwords of
                `registry_logins`, they have at most 64 KiB together.
    """

    registry_logins: list[BuildRegistryLoginInput] | None = None
    secrets: None | StartBuildRequestSecretsType0 = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.start_build_request_secrets_type_0 import (
            StartBuildRequestSecretsType0,  # noqa: PLC0415
        )

        registry_logins: list[dict[str, Any]] | None
        if isinstance(self.registry_logins, list):
            registry_logins = []
            for registry_logins_type_0_item_data in self.registry_logins:
                registry_logins_type_0_item = registry_logins_type_0_item_data.to_dict()
                registry_logins.append(registry_logins_type_0_item)

        else:
            registry_logins = self.registry_logins

        secrets: dict[str, Any] | None
        if isinstance(self.secrets, StartBuildRequestSecretsType0):
            secrets = self.secrets.to_dict()
        else:
            secrets = self.secrets

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update({})
        if registry_logins is not None:
            field_dict["registry_logins"] = registry_logins
        if secrets is not None:
            field_dict["secrets"] = secrets

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.build_registry_login_input import (
            BuildRegistryLoginInput,  # noqa: PLC0415
        )
        from ..models.start_build_request_secrets_type_0 import (
            StartBuildRequestSecretsType0,  # noqa: PLC0415
        )

        d = dict(src_dict)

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

        def _parse_secrets(data: object) -> None | StartBuildRequestSecretsType0:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                secrets_type_0 = StartBuildRequestSecretsType0.from_dict(data)

                return secrets_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | StartBuildRequestSecretsType0, data)

        secrets = _parse_secrets(d.pop("secrets", None))

        start_build_request = cls(
            registry_logins=registry_logins,
            secrets=secrets,
        )

        start_build_request.additional_properties = d
        return start_build_request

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
