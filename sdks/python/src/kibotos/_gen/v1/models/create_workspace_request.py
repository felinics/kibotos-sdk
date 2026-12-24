from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.create_workspace_request_labels_type_0 import (
        CreateWorkspaceRequestLabelsType0,
    )
    from ..models.workspace_network_create_input import WorkspaceNetworkCreateInput
    from ..models.workspace_pack_selector_input import WorkspacePackSelectorInput
    from ..models.workspace_resources_input import WorkspaceResourcesInput
    from ..models.workspace_template_input import WorkspaceTemplateInput
    from ..models.workspace_timeout_input import WorkspaceTimeoutInput
    from ..models.workspace_volume_input import WorkspaceVolumeInput


T = TypeVar("T", bound="CreateWorkspaceRequest")


@_attrs_define(kw_only=True)
class CreateWorkspaceRequest:
    """Describes the workspace to create. Only `template` is required.

    Attributes:
        directories (list[str] | None): Up to 16 absolute paths to mount from the writable layer, as `VOLUME` does in an
            image. They must differ and must not be nested.
        labels (CreateWorkspaceRequestLabelsType0 | None): Your own key-value pairs: at most 64. Keys have 1 to 63
            lowercase letters, digits, `-`, `_` or `.`; values have at most 63 letters, digits, `-`, `_` or `.` and may be
            empty. Both start and end with a letter or digit.
        name (None | str): Display name. It does not have to be unique. Example: agent-runner.
        network (None | WorkspaceNetworkCreateInput): Outbound network policy. Defaults to `public_internet` without
            further rules.
        packs (list[str | WorkspacePackSelectorInput] | None): Up to four different Packs to mount, in this order.
        resources (None | WorkspaceResourcesInput): Compute resources. Defaults apply to each one you omit.
        template (WorkspaceTemplateInput): Selects a template revision by tag or by its identifier. With neither, the
            `latest` tag is used.
        timeout (None | WorkspaceTimeoutInput): When the workspace expires. Defaults to stopping it after one hour, or
            after the limit of the organization if that is shorter.
        volume (None | WorkspaceVolumeInput): A single volume to bind. It cannot be combined with `volumes`. Kept for
            existing clients; use `volumes` instead.
        volumes (list[WorkspaceVolumeInput] | None): Volumes to bind, at most four. They must be in the same zone and
            not bound to another workspace.
        zone (None | str): Zone to create it in. Defaults to the default zone of the organization. Example: global-1.
    """

    template: WorkspaceTemplateInput
    directories: list[str] | None = None
    labels: CreateWorkspaceRequestLabelsType0 | None = None
    name: None | str = None
    network: None | WorkspaceNetworkCreateInput = None
    packs: list[str | WorkspacePackSelectorInput] | None = None
    resources: None | WorkspaceResourcesInput = None
    timeout: None | WorkspaceTimeoutInput = None
    volume: None | WorkspaceVolumeInput = None
    volumes: list[WorkspaceVolumeInput] | None = None
    zone: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.create_workspace_request_labels_type_0 import (
            CreateWorkspaceRequestLabelsType0,  # noqa: PLC0415
        )
        from ..models.workspace_network_create_input import (
            WorkspaceNetworkCreateInput,  # noqa: PLC0415
        )
        from ..models.workspace_pack_selector_input import (
            WorkspacePackSelectorInput,  # noqa: PLC0415
        )
        from ..models.workspace_resources_input import (
            WorkspaceResourcesInput,  # noqa: PLC0415
        )
        from ..models.workspace_timeout_input import (
            WorkspaceTimeoutInput,  # noqa: PLC0415
        )
        from ..models.workspace_volume_input import (
            WorkspaceVolumeInput,  # noqa: PLC0415
        )

        directories: list[str] | None
        if isinstance(self.directories, list):
            directories = self.directories

        else:
            directories = self.directories

        labels: dict[str, Any] | None
        if isinstance(self.labels, CreateWorkspaceRequestLabelsType0):
            labels = self.labels.to_dict()
        else:
            labels = self.labels

        name: None | str
        name = self.name

        network: dict[str, Any] | None
        if isinstance(self.network, WorkspaceNetworkCreateInput):
            network = self.network.to_dict()
        else:
            network = self.network

        packs: list[dict[str, Any] | str] | None
        if isinstance(self.packs, list):
            packs = []
            for packs_type_0_item_data in self.packs:
                packs_type_0_item: dict[str, Any] | str
                if isinstance(packs_type_0_item_data, WorkspacePackSelectorInput):
                    packs_type_0_item = packs_type_0_item_data.to_dict()
                else:
                    packs_type_0_item = packs_type_0_item_data
                packs.append(packs_type_0_item)

        else:
            packs = self.packs

        resources: dict[str, Any] | None
        if isinstance(self.resources, WorkspaceResourcesInput):
            resources = self.resources.to_dict()
        else:
            resources = self.resources

        template = self.template.to_dict()

        timeout: dict[str, Any] | None
        if isinstance(self.timeout, WorkspaceTimeoutInput):
            timeout = self.timeout.to_dict()
        else:
            timeout = self.timeout

        volume: dict[str, Any] | None
        if isinstance(self.volume, WorkspaceVolumeInput):
            volume = self.volume.to_dict()
        else:
            volume = self.volume

        volumes: list[dict[str, Any]] | None
        if isinstance(self.volumes, list):
            volumes = []
            for volumes_type_0_item_data in self.volumes:
                volumes_type_0_item = volumes_type_0_item_data.to_dict()
                volumes.append(volumes_type_0_item)

        else:
            volumes = self.volumes

        zone: None | str
        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "template": template,
            }
        )
        if directories is not None:
            field_dict["directories"] = directories
        if labels is not None:
            field_dict["labels"] = labels
        if name is not None:
            field_dict["name"] = name
        if network is not None:
            field_dict["network"] = network
        if packs is not None:
            field_dict["packs"] = packs
        if resources is not None:
            field_dict["resources"] = resources
        if timeout is not None:
            field_dict["timeout"] = timeout
        if volume is not None:
            field_dict["volume"] = volume
        if volumes is not None:
            field_dict["volumes"] = volumes
        if zone is not None:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.create_workspace_request_labels_type_0 import (
            CreateWorkspaceRequestLabelsType0,  # noqa: PLC0415
        )
        from ..models.workspace_network_create_input import (
            WorkspaceNetworkCreateInput,  # noqa: PLC0415
        )
        from ..models.workspace_pack_selector_input import (
            WorkspacePackSelectorInput,  # noqa: PLC0415
        )
        from ..models.workspace_resources_input import (
            WorkspaceResourcesInput,  # noqa: PLC0415
        )
        from ..models.workspace_template_input import (
            WorkspaceTemplateInput,  # noqa: PLC0415
        )
        from ..models.workspace_timeout_input import (
            WorkspaceTimeoutInput,  # noqa: PLC0415
        )
        from ..models.workspace_volume_input import (
            WorkspaceVolumeInput,  # noqa: PLC0415
        )

        d = dict(src_dict)

        def _parse_directories(data: object) -> list[str] | None:
            if data is None:
                return data
            try:
                if not isinstance(data, list):
                    raise TypeError()
                directories_type_0 = cast(list[str], data)

                return directories_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(list[str] | None, data)

        directories = _parse_directories(d.pop("directories", None))

        def _parse_labels(data: object) -> CreateWorkspaceRequestLabelsType0 | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                labels_type_0 = CreateWorkspaceRequestLabelsType0.from_dict(data)

                return labels_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(CreateWorkspaceRequestLabelsType0 | None, data)

        labels = _parse_labels(d.pop("labels", None))

        def _parse_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        name = _parse_name(d.pop("name", None))

        def _parse_network(data: object) -> None | WorkspaceNetworkCreateInput:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                network_type_0 = WorkspaceNetworkCreateInput.from_dict(data)

                return network_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | WorkspaceNetworkCreateInput, data)

        network = _parse_network(d.pop("network", None))

        def _parse_packs(data: object) -> list[str | WorkspacePackSelectorInput] | None:
            if data is None:
                return data
            try:
                if not isinstance(data, list):
                    raise TypeError()
                packs_type_0 = []
                _packs_type_0 = data
                for packs_type_0_item_data in _packs_type_0:

                    def _parse_packs_type_0_item(
                        data: object,
                    ) -> str | WorkspacePackSelectorInput:
                        try:
                            if not isinstance(data, dict):
                                raise TypeError()
                            componentsschemas_workspace_pack_selector_input_type_1 = (
                                WorkspacePackSelectorInput.from_dict(data)
                            )

                            return (
                                componentsschemas_workspace_pack_selector_input_type_1
                            )
                        except (TypeError, ValueError, AttributeError, KeyError):
                            pass
                        return cast(str | WorkspacePackSelectorInput, data)

                    packs_type_0_item = _parse_packs_type_0_item(packs_type_0_item_data)

                    packs_type_0.append(packs_type_0_item)

                return packs_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(list[str | WorkspacePackSelectorInput] | None, data)

        packs = _parse_packs(d.pop("packs", None))

        def _parse_resources(data: object) -> None | WorkspaceResourcesInput:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                resources_type_0 = WorkspaceResourcesInput.from_dict(data)

                return resources_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | WorkspaceResourcesInput, data)

        resources = _parse_resources(d.pop("resources", None))

        template = WorkspaceTemplateInput.from_dict(d.pop("template"))

        def _parse_timeout(data: object) -> None | WorkspaceTimeoutInput:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                timeout_type_0 = WorkspaceTimeoutInput.from_dict(data)

                return timeout_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | WorkspaceTimeoutInput, data)

        timeout = _parse_timeout(d.pop("timeout", None))

        def _parse_volume(data: object) -> None | WorkspaceVolumeInput:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                volume_type_0 = WorkspaceVolumeInput.from_dict(data)

                return volume_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | WorkspaceVolumeInput, data)

        volume = _parse_volume(d.pop("volume", None))

        def _parse_volumes(data: object) -> list[WorkspaceVolumeInput] | None:
            if data is None:
                return data
            try:
                if not isinstance(data, list):
                    raise TypeError()
                volumes_type_0 = []
                _volumes_type_0 = data
                for volumes_type_0_item_data in _volumes_type_0:
                    volumes_type_0_item = WorkspaceVolumeInput.from_dict(
                        volumes_type_0_item_data
                    )

                    volumes_type_0.append(volumes_type_0_item)

                return volumes_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(list[WorkspaceVolumeInput] | None, data)

        volumes = _parse_volumes(d.pop("volumes", None))

        def _parse_zone(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        zone = _parse_zone(d.pop("zone", None))

        create_workspace_request = cls(
            directories=directories,
            labels=labels,
            name=name,
            network=network,
            packs=packs,
            resources=resources,
            template=template,
            timeout=timeout,
            volume=volume,
            volumes=volumes,
            zone=zone,
        )

        create_workspace_request.additional_properties = d
        return create_workspace_request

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
