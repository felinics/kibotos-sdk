from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.revision_delivery_state import (
    RevisionDeliveryState,
    check_revision_delivery_state,
)
from ..models.revision_selection_state import (
    RevisionSelectionState,
    check_revision_selection_state,
)
from ..models.template_revision_status import (
    TemplateRevisionStatus,
    check_template_revision_status,
)

if TYPE_CHECKING:
    from ..models.failure import Failure
    from ..models.platform_directories import PlatformDirectories
    from ..models.template_process import TemplateProcess
    from ..models.template_revision_source import TemplateRevisionSource


T = TypeVar("T", bound="TemplateRevision")


@_attrs_define(kw_only=True)
class TemplateRevision:
    """One immutable version of a template.

    Attributes:
        created_at (datetime.datetime): Same as `published_at`.
        delivery_reason (None | str): Why `delivery_state` is not `ready`: `capability_mismatch` when nothing in the
            zone meets the requirements of the image, `no_supported_path` when the image must be registered again,
            `observation_stale` when nothing is known now. Null when there is no reason to report.
        delivery_state (RevisionDeliveryState | str):
        failure (Failure | None): Always null at present: a registration that fails creates no revision.
        id (str): Identifier of the revision. Example: r42.
        platform_directories (list[PlatformDirectories]): Directories the image declares with `VOLUME`, for each
            architecture. Every workspace started from the revision mounts them.
        process (TemplateProcess): Settings for processes started from a revision. Not reported at present: `env` is
            empty, `shell` is an empty string, and `user` and `working_dir` are null.
        published_at (datetime.datetime | None): When the revision was registered. Null when not known.
        ready_at (datetime.datetime | None): Same as `published_at`, but null when the revision cannot be selected.
        selection_reason (None | str): Why the revision cannot be selected: `admin_disabled` when an administrator
            disabled it. Null otherwise.
        selection_state (RevisionSelectionState | str):
        size_mib (int | None): Always null at present.
        source (None | TemplateRevisionSource): Always null at present.
        status (str | TemplateRevisionStatus):
        template_id (str): Identifier of the template. Example: python-3.12.
        zones (list[str]): Zones that have the revision.
    """

    created_at: datetime.datetime
    delivery_state: RevisionDeliveryState | str
    id: str
    platform_directories: list[PlatformDirectories]
    process: TemplateProcess
    selection_state: RevisionSelectionState | str
    status: str | TemplateRevisionStatus
    template_id: str
    zones: list[str]
    delivery_reason: None | str = None
    failure: Failure | None = None
    published_at: datetime.datetime | None = None
    ready_at: datetime.datetime | None = None
    selection_reason: None | str = None
    size_mib: int | None = None
    source: None | TemplateRevisionSource = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.failure import Failure  # noqa: PLC0415
        from ..models.template_revision_source import (
            TemplateRevisionSource,  # noqa: PLC0415
        )

        created_at = self.created_at.isoformat()

        delivery_reason: None | str
        delivery_reason = self.delivery_reason

        delivery_state: str
        if isinstance(self.delivery_state, str):
            delivery_state = self.delivery_state
        else:
            delivery_state = self.delivery_state

        failure: dict[str, Any] | None
        if isinstance(self.failure, Failure):
            failure = self.failure.to_dict()
        else:
            failure = self.failure

        id = self.id

        platform_directories = []
        for platform_directories_item_data in self.platform_directories:
            platform_directories_item = platform_directories_item_data.to_dict()
            platform_directories.append(platform_directories_item)

        process = self.process.to_dict()

        published_at: None | str
        if isinstance(self.published_at, datetime.datetime):
            published_at = self.published_at.isoformat()
        else:
            published_at = self.published_at

        ready_at: None | str
        if isinstance(self.ready_at, datetime.datetime):
            ready_at = self.ready_at.isoformat()
        else:
            ready_at = self.ready_at

        selection_reason: None | str
        selection_reason = self.selection_reason

        selection_state: str
        if isinstance(self.selection_state, str):
            selection_state = self.selection_state
        else:
            selection_state = self.selection_state

        size_mib: int | None
        size_mib = self.size_mib

        source: dict[str, Any] | None
        if isinstance(self.source, TemplateRevisionSource):
            source = self.source.to_dict()
        else:
            source = self.source

        status: str
        if isinstance(self.status, str):
            status = self.status
        else:
            status = self.status

        template_id = self.template_id

        zones = self.zones

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "created_at": created_at,
                "delivery_state": delivery_state,
                "id": id,
                "platform_directories": platform_directories,
                "process": process,
                "selection_state": selection_state,
                "status": status,
                "template_id": template_id,
                "zones": zones,
            }
        )
        if delivery_reason is not None:
            field_dict["delivery_reason"] = delivery_reason
        if failure is not None:
            field_dict["failure"] = failure
        if published_at is not None:
            field_dict["published_at"] = published_at
        if ready_at is not None:
            field_dict["ready_at"] = ready_at
        if selection_reason is not None:
            field_dict["selection_reason"] = selection_reason
        if size_mib is not None:
            field_dict["size_mib"] = size_mib
        if source is not None:
            field_dict["source"] = source

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.failure import Failure  # noqa: PLC0415
        from ..models.platform_directories import PlatformDirectories  # noqa: PLC0415
        from ..models.template_process import TemplateProcess  # noqa: PLC0415
        from ..models.template_revision_source import (
            TemplateRevisionSource,  # noqa: PLC0415
        )

        d = dict(src_dict)
        created_at = datetime.datetime.fromisoformat(d.pop("created_at"))

        def _parse_delivery_reason(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        delivery_reason = _parse_delivery_reason(d.pop("delivery_reason", None))

        def _parse_delivery_state(data: object) -> RevisionDeliveryState | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                delivery_state_type_0 = check_revision_delivery_state(data)

                return delivery_state_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(RevisionDeliveryState | str, data)

        delivery_state = _parse_delivery_state(d.pop("delivery_state"))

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

        id = d.pop("id")

        platform_directories = []
        _platform_directories = d.pop("platform_directories")
        for platform_directories_item_data in _platform_directories:
            platform_directories_item = PlatformDirectories.from_dict(
                platform_directories_item_data
            )

            platform_directories.append(platform_directories_item)

        process = TemplateProcess.from_dict(d.pop("process"))

        def _parse_published_at(data: object) -> datetime.datetime | None:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                published_at_type_0 = datetime.datetime.fromisoformat(data)

                return published_at_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(datetime.datetime | None, data)

        published_at = _parse_published_at(d.pop("published_at", None))

        def _parse_ready_at(data: object) -> datetime.datetime | None:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                ready_at_type_0 = datetime.datetime.fromisoformat(data)

                return ready_at_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(datetime.datetime | None, data)

        ready_at = _parse_ready_at(d.pop("ready_at", None))

        def _parse_selection_reason(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        selection_reason = _parse_selection_reason(d.pop("selection_reason", None))

        def _parse_selection_state(data: object) -> RevisionSelectionState | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                selection_state_type_0 = check_revision_selection_state(data)

                return selection_state_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(RevisionSelectionState | str, data)

        selection_state = _parse_selection_state(d.pop("selection_state"))

        def _parse_size_mib(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        size_mib = _parse_size_mib(d.pop("size_mib", None))

        def _parse_source(data: object) -> None | TemplateRevisionSource:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                source_type_0 = TemplateRevisionSource.from_dict(data)

                return source_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(None | TemplateRevisionSource, data)

        source = _parse_source(d.pop("source", None))

        def _parse_status(data: object) -> str | TemplateRevisionStatus:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                status_type_0 = check_template_revision_status(data)

                return status_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(str | TemplateRevisionStatus, data)

        status = _parse_status(d.pop("status"))

        template_id = d.pop("template_id")

        zones = cast(list[str], d.pop("zones"))

        template_revision = cls(
            created_at=created_at,
            delivery_reason=delivery_reason,
            delivery_state=delivery_state,
            failure=failure,
            id=id,
            platform_directories=platform_directories,
            process=process,
            published_at=published_at,
            ready_at=ready_at,
            selection_reason=selection_reason,
            selection_state=selection_state,
            size_mib=size_mib,
            source=source,
            status=status,
            template_id=template_id,
            zones=zones,
        )

        template_revision.additional_properties = d
        return template_revision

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
