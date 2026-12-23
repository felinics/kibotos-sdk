"""The data of a workspace and the requests that change it. No I/O."""

from __future__ import annotations

import datetime
from collections.abc import Mapping, Sequence
from typing import Any, TypeAlias

from ._convert import model, optional
from ._gen.v1.models.create_workspace_request import CreateWorkspaceRequest
from ._gen.v1.models.create_workspace_request_labels_type_0 import (
    CreateWorkspaceRequestLabelsType0,
)
from ._gen.v1.models.failure import Failure
from ._gen.v1.models.guest_observation import GuestObservation
from ._gen.v1.models.storage_observation import StorageObservation
from ._gen.v1.models.workspace import Workspace as WorkspaceData
from ._gen.v1.models.workspace_directory import WorkspaceDirectory
from ._gen.v1.models.workspace_labels import WorkspaceLabels
from ._gen.v1.models.workspace_network import WorkspaceNetwork
from ._gen.v1.models.workspace_network_create_input import WorkspaceNetworkCreateInput
from ._gen.v1.models.workspace_pack import WorkspacePack
from ._gen.v1.models.workspace_pack_selector_input import WorkspacePackSelectorInput
from ._gen.v1.models.workspace_resources import WorkspaceResources
from ._gen.v1.models.workspace_resources_input import WorkspaceResourcesInput
from ._gen.v1.models.workspace_status import WorkspaceStatus
from ._gen.v1.models.workspace_stop import WorkspaceStop
from ._gen.v1.models.workspace_template import WorkspaceTemplate
from ._gen.v1.models.workspace_template_input import WorkspaceTemplateInput
from ._gen.v1.models.workspace_timeout import WorkspaceTimeout
from ._gen.v1.models.workspace_timeout_input import WorkspaceTimeoutInput
from ._gen.v1.models.workspace_volume import WorkspaceVolume
from ._gen.v1.models.workspace_volume_input import WorkspaceVolumeInput
from .errors import KibotosError, NotFoundError

TemplateInput: TypeAlias = str | WorkspaceTemplateInput | Mapping[str, Any]
PackInput: TypeAlias = str | WorkspacePackSelectorInput | Mapping[str, Any]
VolumeInput: TypeAlias = str | WorkspaceVolumeInput | Mapping[str, Any]
TimeoutInput: TypeAlias = WorkspaceTimeoutInput | Mapping[str, Any]


def template_input(value: TemplateInput) -> WorkspaceTemplateInput:
    if isinstance(value, str):
        return WorkspaceTemplateInput(id=value)
    return model(WorkspaceTemplateInput, value)


def pack_inputs(values: Sequence[PackInput]) -> list[WorkspacePackSelectorInput | str]:
    if isinstance(values, str):
        raise TypeError("packs is a list")
    return [
        value if isinstance(value, str) else model(WorkspacePackSelectorInput, value)
        for value in values
    ]


def volume_inputs(values: Sequence[VolumeInput]) -> list[WorkspaceVolumeInput]:
    if isinstance(values, str):
        raise TypeError("volumes is a list")
    return [
        WorkspaceVolumeInput(id=value)
        if isinstance(value, str)
        else model(WorkspaceVolumeInput, value)
        for value in values
    ]


def with_volume(
    attached: Sequence[WorkspaceVolume], volume: WorkspaceVolumeInput
) -> list[WorkspaceVolumeInput]:
    """The volumes of a workspace and another one, or with new options for one of them."""
    if all(item.id != volume.id for item in attached):
        return [*map(_as_input, attached), volume]
    return [volume if item.id == volume.id else _as_input(item) for item in attached]


def without_volume(
    attached: Sequence[WorkspaceVolume], volume_id: str, workspace_id: str
) -> list[WorkspaceVolumeInput]:
    volumes = [_as_input(item) for item in attached if item.id != volume_id]
    if len(volumes) == len(attached):
        raise NotFoundError(
            f"The volume {volume_id} is not attached to the workspace {workspace_id}",
            status=404,
            code="not_found",
        )
    return volumes


def _as_input(volume: WorkspaceVolume) -> WorkspaceVolumeInput:
    return WorkspaceVolumeInput(
        id=volume.id,
        mount_path=volume.mount_path,
        delete_with_workspace=volume.delete_with_workspace,
    )


def create_request(
    template: TemplateInput,
    *,
    name: str | None,
    zone: str | None,
    resources: WorkspaceResourcesInput | Mapping[str, Any] | None,
    network: WorkspaceNetworkCreateInput | Mapping[str, Any] | None,
    volumes: Sequence[VolumeInput] | None,
    packs: Sequence[PackInput] | None,
    directories: Sequence[str] | None,
    timeout: TimeoutInput | None,
    labels: Mapping[str, str] | None,
) -> CreateWorkspaceRequest:
    return CreateWorkspaceRequest(
        template=template_input(template),
        name=name,
        zone=zone,
        resources=optional(WorkspaceResourcesInput, resources),
        network=optional(WorkspaceNetworkCreateInput, network),
        volumes=volume_inputs(volumes) if volumes is not None else None,
        packs=pack_inputs(packs) if packs is not None else None,
        directories=list(directories) if directories is not None else None,
        timeout=optional(WorkspaceTimeoutInput, timeout),
        labels=optional(CreateWorkspaceRequestLabelsType0, labels),
    )


class WorkspaceFields:
    """The data of a workspace, as the API reported it last. ``refresh()`` gets it again."""

    def __init__(self, id: str, data: WorkspaceData | None) -> None:
        self._id = id
        self._data = data

    def __repr__(self) -> str:
        status = f" status={self._data.status!r}" if self._data is not None else ""
        return f"<{type(self).__name__} id={self._id!r}{status}>"

    @property
    def id(self) -> str:
        return self._id

    @property
    def data(self) -> WorkspaceData:
        """Everything the API reported, as one object."""
        if self._data is None:
            raise KibotosError(
                f"The data of the workspace {self._id} has not been requested. "
                "Call refresh() first, or use workspaces.get()."
            )
        return self._data

    def to_dict(self) -> dict[str, Any]:
        """The data as the JSON object the API sent."""
        return self.data.to_dict()

    @property
    def name(self) -> str | None:
        return self.data.name

    @property
    def status(self) -> WorkspaceStatus | str:
        """For example ``available``, which means that it is running and can be used."""
        return self.data.status

    @property
    def zone(self) -> str:
        return self.data.zone

    @property
    def labels(self) -> WorkspaceLabels:
        return self.data.labels

    @property
    def template(self) -> WorkspaceTemplate:
        return self.data.template

    @property
    def resources(self) -> WorkspaceResources:
        return self.data.resources

    @property
    def network(self) -> WorkspaceNetwork:
        """The policy for outbound traffic."""
        return self.data.network

    @property
    def packs(self) -> list[WorkspacePack]:
        return self.data.packs

    @property
    def volumes(self) -> list[WorkspaceVolume]:
        return self.data.volumes

    @property
    def volume(self) -> WorkspaceVolume | None:
        """The first of ``volumes``."""
        return self.data.volume

    @property
    def directories(self) -> list[str]:
        """Paths the next start mounts from the writable layer, besides those of the template."""
        return self.data.directories

    @property
    def directories_revision(self) -> int:
        return self.data.directories_revision

    @property
    def directory_observations(self) -> list[WorkspaceDirectory]:
        """What the last start did with every directory."""
        return self.data.directory_observations

    @property
    def storage_observations(self) -> list[StorageObservation]:
        """Disks that failed a read or write since the last start."""
        return self.data.storage_observations

    @property
    def guest_observation(self) -> GuestObservation | None:
        """The last health report from inside the workspace."""
        return self.data.guest_observation

    @property
    def timeout(self) -> WorkspaceTimeout | None:
        """When the workspace expires, and what happens then."""
        return self.data.timeout

    @property
    def failure(self) -> Failure | None:
        """Why the workspace failed."""
        return self.data.failure

    @property
    def last_stop(self) -> WorkspaceStop | None:
        """How and why it was stopped, until the next start."""
        return self.data.last_stop

    @property
    def created_at(self) -> datetime.datetime:
        return self.data.created_at

    @property
    def updated_at(self) -> datetime.datetime:
        return self.data.updated_at
