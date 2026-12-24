from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.create_workspace_request_labels import CreateWorkspaceRequestLabels
    from ..models.workspace_network_create_input import WorkspaceNetworkCreateInput
    from ..models.workspace_pack_selector_input_type_1 import WorkspacePackSelectorInputType1
    from ..models.workspace_resources_input import WorkspaceResourcesInput
    from ..models.workspace_template_input import WorkspaceTemplateInput
    from ..models.workspace_timeout_input import WorkspaceTimeoutInput
    from ..models.workspace_volume_input import WorkspaceVolumeInput


T = TypeVar("T", bound="CreateWorkspaceRequest")


@_attrs_define
class CreateWorkspaceRequest:
    """Describes the workspace to create. Only `template` is required.

    Attributes:
        template (WorkspaceTemplateInput): Selects a template revision by tag or by its identifier. With neither, the
            `latest` tag is used.
        directories (list[str] | Unset): Up to 16 absolute paths to mount from the writable layer, as `VOLUME` does in
            an image. They must differ and must not be nested.
        labels (CreateWorkspaceRequestLabels | Unset): Your own key-value pairs: at most 64. Keys have 1 to 63 lowercase
            letters, digits, `-`, `_` or `.`; values have at most 63 letters, digits, `-`, `_` or `.` and may be empty. Both
            start and end with a letter or digit.
        name (str | Unset): Display name. It does not have to be unique. Example: agent-runner.
        network (WorkspaceNetworkCreateInput | Unset): The outbound network policy of a new workspace.
        packs (list[str | WorkspacePackSelectorInputType1] | Unset): Up to four different Packs to mount, in this order.
        resources (WorkspaceResourcesInput | Unset): Compute resources to set. The zone may set upper limits.
        timeout (WorkspaceTimeoutInput | Unset): Sets when a workspace expires, counted from now.
        volume (WorkspaceVolumeInput | Unset): Binds an existing volume to a workspace in the same zone.
        volumes (list[WorkspaceVolumeInput] | Unset): Volumes to bind, at most four. They must be in the same zone and
            not bound to another workspace.
        zone (str | Unset): Zone to create it in. Defaults to the default zone of the organization. Example: global-1.
    """

    template: WorkspaceTemplateInput
    directories: list[str] | Unset = UNSET
    labels: CreateWorkspaceRequestLabels | Unset = UNSET
    name: str | Unset = UNSET
    network: WorkspaceNetworkCreateInput | Unset = UNSET
    packs: list[str | WorkspacePackSelectorInputType1] | Unset = UNSET
    resources: WorkspaceResourcesInput | Unset = UNSET
    timeout: WorkspaceTimeoutInput | Unset = UNSET
    volume: WorkspaceVolumeInput | Unset = UNSET
    volumes: list[WorkspaceVolumeInput] | Unset = UNSET
    zone: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.workspace_pack_selector_input_type_1 import (
            WorkspacePackSelectorInputType1,  # noqa: PLC0415
        )

        template = self.template.to_dict()

        directories: list[str] | Unset = UNSET
        if not isinstance(self.directories, Unset):
            directories = self.directories

        labels: dict[str, Any] | Unset = UNSET
        if not isinstance(self.labels, Unset):
            labels = self.labels.to_dict()

        name = self.name

        network: dict[str, Any] | Unset = UNSET
        if not isinstance(self.network, Unset):
            network = self.network.to_dict()

        packs: list[dict[str, Any] | str] | Unset = UNSET
        if not isinstance(self.packs, Unset):
            packs = []
            for packs_item_data in self.packs:
                packs_item: dict[str, Any] | str
                if isinstance(packs_item_data, WorkspacePackSelectorInputType1):
                    packs_item = packs_item_data.to_dict()
                else:
                    packs_item = packs_item_data
                packs.append(packs_item)

        resources: dict[str, Any] | Unset = UNSET
        if not isinstance(self.resources, Unset):
            resources = self.resources.to_dict()

        timeout: dict[str, Any] | Unset = UNSET
        if not isinstance(self.timeout, Unset):
            timeout = self.timeout.to_dict()

        volume: dict[str, Any] | Unset = UNSET
        if not isinstance(self.volume, Unset):
            volume = self.volume.to_dict()

        volumes: list[dict[str, Any]] | Unset = UNSET
        if not isinstance(self.volumes, Unset):
            volumes = []
            for volumes_item_data in self.volumes:
                volumes_item = volumes_item_data.to_dict()
                volumes.append(volumes_item)

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "template": template,
            }
        )
        if directories is not UNSET:
            field_dict["directories"] = directories
        if labels is not UNSET:
            field_dict["labels"] = labels
        if name is not UNSET:
            field_dict["name"] = name
        if network is not UNSET:
            field_dict["network"] = network
        if packs is not UNSET:
            field_dict["packs"] = packs
        if resources is not UNSET:
            field_dict["resources"] = resources
        if timeout is not UNSET:
            field_dict["timeout"] = timeout
        if volume is not UNSET:
            field_dict["volume"] = volume
        if volumes is not UNSET:
            field_dict["volumes"] = volumes
        if zone is not UNSET:
            field_dict["zone"] = zone

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.create_workspace_request_labels import (
            CreateWorkspaceRequestLabels,  # noqa: PLC0415
        )
        from ..models.workspace_network_create_input import (
            WorkspaceNetworkCreateInput,  # noqa: PLC0415
        )
        from ..models.workspace_pack_selector_input_type_1 import (
            WorkspacePackSelectorInputType1,  # noqa: PLC0415
        )
        from ..models.workspace_resources_input import WorkspaceResourcesInput  # noqa: PLC0415
        from ..models.workspace_template_input import WorkspaceTemplateInput  # noqa: PLC0415
        from ..models.workspace_timeout_input import WorkspaceTimeoutInput  # noqa: PLC0415
        from ..models.workspace_volume_input import WorkspaceVolumeInput  # noqa: PLC0415

        d = dict(src_dict)
        template = WorkspaceTemplateInput.from_dict(d.pop("template"))

        directories = cast(list[str], d.pop("directories", UNSET))

        _labels = d.pop("labels", UNSET)
        labels: CreateWorkspaceRequestLabels | Unset
        if isinstance(_labels, Unset):
            labels = UNSET
        else:
            labels = CreateWorkspaceRequestLabels.from_dict(_labels)

        name = d.pop("name", UNSET)

        _network = d.pop("network", UNSET)
        network: WorkspaceNetworkCreateInput | Unset
        if isinstance(_network, Unset):
            network = UNSET
        else:
            network = WorkspaceNetworkCreateInput.from_dict(_network)

        _packs = d.pop("packs", UNSET)
        packs: list[str | WorkspacePackSelectorInputType1] | Unset = UNSET
        if _packs is not UNSET:
            packs = []
            for packs_item_data in _packs:

                def _parse_packs_item(data: object) -> str | WorkspacePackSelectorInputType1:
                    try:
                        if not isinstance(data, dict):
                            raise TypeError()
                        componentsschemas_workspace_pack_selector_input_type_1 = (
                            WorkspacePackSelectorInputType1.from_dict(data)
                        )

                        return componentsschemas_workspace_pack_selector_input_type_1
                    except (TypeError, ValueError, AttributeError, KeyError):
                        pass
                    return cast(str | WorkspacePackSelectorInputType1, data)

                packs_item = _parse_packs_item(packs_item_data)

                packs.append(packs_item)

        _resources = d.pop("resources", UNSET)
        resources: WorkspaceResourcesInput | Unset
        if isinstance(_resources, Unset):
            resources = UNSET
        else:
            resources = WorkspaceResourcesInput.from_dict(_resources)

        _timeout = d.pop("timeout", UNSET)
        timeout: WorkspaceTimeoutInput | Unset
        if isinstance(_timeout, Unset):
            timeout = UNSET
        else:
            timeout = WorkspaceTimeoutInput.from_dict(_timeout)

        _volume = d.pop("volume", UNSET)
        volume: WorkspaceVolumeInput | Unset
        if isinstance(_volume, Unset):
            volume = UNSET
        else:
            volume = WorkspaceVolumeInput.from_dict(_volume)

        _volumes = d.pop("volumes", UNSET)
        volumes: list[WorkspaceVolumeInput] | Unset = UNSET
        if _volumes is not UNSET:
            volumes = []
            for volumes_item_data in _volumes:
                volumes_item = WorkspaceVolumeInput.from_dict(volumes_item_data)

                volumes.append(volumes_item)

        zone = d.pop("zone", UNSET)

        create_workspace_request = cls(
            template=template,
            directories=directories,
            labels=labels,
            name=name,
            network=network,
            packs=packs,
            resources=resources,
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
