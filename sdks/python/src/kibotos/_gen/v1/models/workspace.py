from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.workspace_status import WorkspaceStatus, check_workspace_status

if TYPE_CHECKING:
    from ..models.failure import Failure
    from ..models.guest_observation import GuestObservation
    from ..models.storage_observation import StorageObservation
    from ..models.workspace_directory import WorkspaceDirectory
    from ..models.workspace_labels import WorkspaceLabels
    from ..models.workspace_network import WorkspaceNetwork
    from ..models.workspace_pack import WorkspacePack
    from ..models.workspace_resources import WorkspaceResources
    from ..models.workspace_stop import WorkspaceStop
    from ..models.workspace_template import WorkspaceTemplate
    from ..models.workspace_timeout import WorkspaceTimeout
    from ..models.workspace_volume import WorkspaceVolume


T = TypeVar("T", bound="Workspace")


@_attrs_define(kw_only=True)
class Workspace:
    """An isolated Linux machine that runs from a template.

    Attributes:
        created_at (datetime.datetime): When the workspace was created.
        directories (list[str]): Paths set on the workspace that the next start mounts from the writable layer.
            Directories the template declares are not listed here.
        directories_revision (int): Revision of `directories`. Pass it as `expected_directories_revision` to change the
            list.
        directory_observations (list[WorkspaceDirectory]): What the latest start did with each directory, including
            those the template declares and those removed since. Empty before the first start.
        failure (Failure | None): Why the workspace failed. Null unless `status` is `failed`.
        guest_observation (GuestObservation | None): Latest health report from inside the workspace. Null while the
            workspace is not running and before the first report.
        id (str): Identifier of the workspace. Example: wks_01jd8k3m9qv7x2n4p6r8t0w2y4.
        labels (WorkspaceLabels): Your own key-value pairs, for filtering and bookkeeping. At most 64.
        last_stop (None | WorkspaceStop): The latest stop, while it is in progress and until the next start. Null
            otherwise.
        name (None | str): Display name. It does not have to be unique. Null when not set. Example: agent-runner.
        network (WorkspaceNetwork): Outbound network policy of a workspace.
        packs (list[WorkspacePack]): Packs bound to the workspace, in mount order.
        resources (WorkspaceResources): Compute resources of a workspace.
        status (str | WorkspaceStatus):
        storage_observations (list[StorageObservation]): Disks on which a read or write failed during the current run.
            Data written to them may be lost: stop the workspace, start it again and check the data. Empty when there was no
            failure.
        template (WorkspaceTemplate): The template revision a workspace was created from.
        timeout (None | WorkspaceTimeout): When the workspace expires. Null when it does not expire.
        updated_at (datetime.datetime): When the workspace last changed.
        volume (None | WorkspaceVolume): The first entry of `volumes`, or null when there is none. Kept for existing
            clients; read `volumes` instead.
        volumes (list[WorkspaceVolume]): Volumes bound to the workspace.
        zone (str): Zone the workspace is in. It cannot change. Example: global-1.
    """

    created_at: datetime.datetime
    directories: list[str]
    directories_revision: int
    directory_observations: list[WorkspaceDirectory]
    id: str
    labels: WorkspaceLabels
    network: WorkspaceNetwork
    packs: list[WorkspacePack]
    resources: WorkspaceResources
    status: str | WorkspaceStatus
    storage_observations: list[StorageObservation]
    template: WorkspaceTemplate
    updated_at: datetime.datetime
    volumes: list[WorkspaceVolume]
    zone: str
    failure: Failure | None = None
    guest_observation: GuestObservation | None = None
    last_stop: None | WorkspaceStop = None
    name: None | str = None
    timeout: None | WorkspaceTimeout = None
    volume: None | WorkspaceVolume = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.failure import Failure  # noqa: PLC0415
        from ..models.guest_observation import GuestObservation  # noqa: PLC0415
        from ..models.workspace_stop import WorkspaceStop  # noqa: PLC0415
        from ..models.workspace_timeout import WorkspaceTimeout  # noqa: PLC0415
        from ..models.workspace_volume import WorkspaceVolume  # noqa: PLC0415

        created_at = self.created_at.isoformat()

        directories = self.directories

        directories_revision = self.directories_revision

        directory_observations = []
        for directory_observations_item_data in self.directory_observations:
            directory_observations_item = directory_observations_item_data.to_dict()
            directory_observations.append(directory_observations_item)

        failure: dict[str, Any] | None
        if isinstance(self.failure, Failure):
            failure = self.failure.to_dict()
        else:
            failure = self.failure

        guest_observation: dict[str, Any] | None
        if isinstance(self.guest_observation, GuestObservation):
            guest_observation = self.guest_observation.to_dict()
        else:
            guest_observation = self.guest_observation

        id = self.id

        labels = self.labels.to_dict()

        last_stop: dict[str, Any] | None
        if isinstance(self.last_stop, WorkspaceStop):
            last_stop = self.last_stop.to_dict()
        else:
            last_stop = self.last_stop

        name: None | str
        name = self.name

        network = self.network.to_dict()

        packs = []
        for packs_item_data in self.packs:
            packs_item = packs_item_data.to_dict()
            packs.append(packs_item)

        resources = self.resources.to_dict()

        status: str
        if isinstance(self.status, str):
            status = self.status
        else:
            status = self.status

        storage_observations = []
        for storage_observations_item_data in self.storage_observations:
            storage_observations_item = storage_observations_item_data.to_dict()
            storage_observations.append(storage_observations_item)

        template = self.template.to_dict()

        timeout: dict[str, Any] | None
        if isinstance(self.timeout, WorkspaceTimeout):
            timeout = self.timeout.to_dict()
        else:
            timeout = self.timeout

        updated_at = self.updated_at.isoformat()

        volume: dict[str, Any] | None
        if isinstance(self.volume, WorkspaceVolume):
            volume = self.volume.to_dict()
        else:
            volume = self.volume

        volumes = []
        for volumes_item_data in self.volumes:
            volumes_item = volumes_item_data.to_dict()
            volumes.append(volumes_item)

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "created_at": created_at,
                "directories": directories,
                "directories_revision": directories_revision,
                "directory_observations": directory_observations,
                "id": id,
                "labels": labels,
                "network": network,
                "packs": packs,
                "resources": resources,
                "status": status,
                "storage_observations": storage_observations,
                "template": template,
                "updated_at": updated_at,
                "volumes": volumes,
                "zone": zone,
            }
        )
        if failure is not None:
            field_dict["failure"] = failure
        if guest_observation is not None:
            field_dict["guest_observation"] = guest_observation
        if last_stop is not None:
            field_dict["last_stop"] = last_stop
        if name is not None:
            field_dict["name"] = name
        if timeout is not None:
            field_dict["timeout"] = timeout
        if volume is not None:
            field_dict["volume"] = volume

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.failure import Failure  # noqa: PLC0415
        from ..models.guest_observation import GuestObservation  # noqa: PLC0415
        from ..models.storage_observation import StorageObservation  # noqa: PLC0415
        from ..models.workspace_directory import WorkspaceDirectory  # noqa: PLC0415
        from ..models.workspace_labels import WorkspaceLabels  # noqa: PLC0415
        from ..models.workspace_network import WorkspaceNetwork  # noqa: PLC0415
        from ..models.workspace_pack import WorkspacePack  # noqa: PLC0415
        from ..models.workspace_resources import WorkspaceResources  # noqa: PLC0415
        from ..models.workspace_stop import WorkspaceStop  # noqa: PLC0415
        from ..models.workspace_template import WorkspaceTemplate  # noqa: PLC0415
        from ..models.workspace_timeout import WorkspaceTimeout  # noqa: PLC0415
        from ..models.workspace_volume import WorkspaceVolume  # noqa: PLC0415

        d = dict(src_dict)
        created_at = datetime.datetime.fromisoformat(d.pop("created_at"))

        directories = cast(list[str], d.pop("directories"))

        directories_revision = d.pop("directories_revision")

        directory_observations = []
        _directory_observations = d.pop("directory_observations")
        for directory_observations_item_data in _directory_observations:
            directory_observations_item = WorkspaceDirectory.from_dict(
                directory_observations_item_data
            )

            directory_observations.append(directory_observations_item)

        def _parse_failure(data: object) -> Failure | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                failure_type_0 = Failure.from_dict(data)

                return failure_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(Failure | None, data)

        failure = _parse_failure(d.pop("failure", None))

        def _parse_guest_observation(data: object) -> GuestObservation | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                guest_observation_type_0 = GuestObservation.from_dict(data)

                return guest_observation_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(GuestObservation | None, data)

        guest_observation = _parse_guest_observation(d.pop("guest_observation", None))

        id = d.pop("id")

        labels = WorkspaceLabels.from_dict(d.pop("labels"))

        def _parse_last_stop(data: object) -> None | WorkspaceStop:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                last_stop_type_0 = WorkspaceStop.from_dict(data)

                return last_stop_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | WorkspaceStop, data)

        last_stop = _parse_last_stop(d.pop("last_stop", None))

        def _parse_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        name = _parse_name(d.pop("name", None))

        network = WorkspaceNetwork.from_dict(d.pop("network"))

        packs = []
        _packs = d.pop("packs")
        for packs_item_data in _packs:
            packs_item = WorkspacePack.from_dict(packs_item_data)

            packs.append(packs_item)

        resources = WorkspaceResources.from_dict(d.pop("resources"))

        def _parse_status(data: object) -> str | WorkspaceStatus:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                status_type_0 = check_workspace_status(data)

                return status_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(str | WorkspaceStatus, data)

        status = _parse_status(d.pop("status"))

        storage_observations = []
        _storage_observations = d.pop("storage_observations")
        for storage_observations_item_data in _storage_observations:
            storage_observations_item = StorageObservation.from_dict(
                storage_observations_item_data
            )

            storage_observations.append(storage_observations_item)

        template = WorkspaceTemplate.from_dict(d.pop("template"))

        def _parse_timeout(data: object) -> None | WorkspaceTimeout:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                timeout_type_0 = WorkspaceTimeout.from_dict(data)

                return timeout_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | WorkspaceTimeout, data)

        timeout = _parse_timeout(d.pop("timeout", None))

        updated_at = datetime.datetime.fromisoformat(d.pop("updated_at"))

        def _parse_volume(data: object) -> None | WorkspaceVolume:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                volume_type_0 = WorkspaceVolume.from_dict(data)

                return volume_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | WorkspaceVolume, data)

        volume = _parse_volume(d.pop("volume", None))

        volumes = []
        _volumes = d.pop("volumes")
        for volumes_item_data in _volumes:
            volumes_item = WorkspaceVolume.from_dict(volumes_item_data)

            volumes.append(volumes_item)

        zone = d.pop("zone")

        workspace = cls(
            created_at=created_at,
            directories=directories,
            directories_revision=directories_revision,
            directory_observations=directory_observations,
            failure=failure,
            guest_observation=guest_observation,
            id=id,
            labels=labels,
            last_stop=last_stop,
            name=name,
            network=network,
            packs=packs,
            resources=resources,
            status=status,
            storage_observations=storage_observations,
            template=template,
            timeout=timeout,
            updated_at=updated_at,
            volume=volume,
            volumes=volumes,
            zone=zone,
        )

        workspace.additional_properties = d
        return workspace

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
