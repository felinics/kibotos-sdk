from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.build_kind import BuildKind, check_build_kind
from ..models.build_status import BuildStatus, check_build_status

if TYPE_CHECKING:
    from ..models.build_failure import BuildFailure
    from ..models.build_result import BuildResult
    from ..models.build_source import BuildSource


T = TypeVar("T", bound="Build")


@_attrs_define(kw_only=True)
class Build:
    """A build of a template or Pack.

    Attributes:
        created_at (datetime.datetime): When the build was created.
        display_name (None | str): Display name given to the template or Pack. Null when a new revision keeps the
            current one. Example: My app.
        ended_at (datetime.datetime | None): When the build succeeded, failed or was canceled. Null until then.
        failure (BuildFailure | None): Why the build failed. Null unless the status is `failed`.
        id (str): ID of the build. Example: bld_01jd8k3m9qv7x2n4p6r8t0w2y5.
        kind (BuildKind | str):
        result (BuildResult | None): What the build registered. Null unless the status is `succeeded`.
        revision_of (None | str): Template or Pack that gets a new revision. Null when the build creates a new one.
            Example: tpl_01jd8k3m9qv7x2n4p6r8t0w2y5.
        source (BuildSource): Where the content of a build comes from.
        start_deadline_at (datetime.datetime | None): When the build fails with `source_timeout` unless it has been
            started. It is set again once the build reaches `awaiting_source`, so that `preparing` takes none of the time.
            Null for a build from an image.
        started_at (datetime.datetime | None): When the build was started. Null until then.
        status (BuildStatus | str):
        tags (list[str]): Tags that move to the new revision. Example: ['latest'].
        workspace_id (None | str): Workspace the build runs in. It is deleted when the build ends. Null while the build
            is `preparing`. Example: wks_01jd8k3m9qv7x2n4p6r8t0w2y4.
        zone (str): Zone of the build and of the template or Pack. Example: global-1.
    """

    created_at: datetime.datetime
    id: str
    kind: BuildKind | str
    source: BuildSource
    status: BuildStatus | str
    tags: list[str]
    zone: str
    display_name: None | str = None
    ended_at: datetime.datetime | None = None
    failure: BuildFailure | None = None
    result: BuildResult | None = None
    revision_of: None | str = None
    start_deadline_at: datetime.datetime | None = None
    started_at: datetime.datetime | None = None
    workspace_id: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.build_failure import BuildFailure  # noqa: PLC0415
        from ..models.build_result import BuildResult  # noqa: PLC0415

        created_at = self.created_at.isoformat()

        display_name: None | str
        display_name = self.display_name

        ended_at: None | str
        if isinstance(self.ended_at, datetime.datetime):
            ended_at = self.ended_at.isoformat()
        else:
            ended_at = self.ended_at

        failure: dict[str, Any] | None
        if isinstance(self.failure, BuildFailure):
            failure = self.failure.to_dict()
        else:
            failure = self.failure

        id = self.id

        kind: str
        if isinstance(self.kind, str):
            kind = self.kind
        else:
            kind = self.kind

        result: dict[str, Any] | None
        if isinstance(self.result, BuildResult):
            result = self.result.to_dict()
        else:
            result = self.result

        revision_of: None | str
        revision_of = self.revision_of

        source = self.source.to_dict()

        start_deadline_at: None | str
        if isinstance(self.start_deadline_at, datetime.datetime):
            start_deadline_at = self.start_deadline_at.isoformat()
        else:
            start_deadline_at = self.start_deadline_at

        started_at: None | str
        if isinstance(self.started_at, datetime.datetime):
            started_at = self.started_at.isoformat()
        else:
            started_at = self.started_at

        status: str
        if isinstance(self.status, str):
            status = self.status
        else:
            status = self.status

        tags = self.tags

        workspace_id: None | str
        workspace_id = self.workspace_id

        zone = self.zone

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "created_at": created_at,
                "id": id,
                "kind": kind,
                "source": source,
                "status": status,
                "tags": tags,
                "zone": zone,
            }
        )
        if display_name is not None:
            field_dict["display_name"] = display_name
        if ended_at is not None:
            field_dict["ended_at"] = ended_at
        if failure is not None:
            field_dict["failure"] = failure
        if result is not None:
            field_dict["result"] = result
        if revision_of is not None:
            field_dict["revision_of"] = revision_of
        if start_deadline_at is not None:
            field_dict["start_deadline_at"] = start_deadline_at
        if started_at is not None:
            field_dict["started_at"] = started_at
        if workspace_id is not None:
            field_dict["workspace_id"] = workspace_id

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.build_failure import BuildFailure  # noqa: PLC0415
        from ..models.build_result import BuildResult  # noqa: PLC0415
        from ..models.build_source import BuildSource  # noqa: PLC0415

        d = dict(src_dict)
        created_at = datetime.datetime.fromisoformat(d.pop("created_at"))

        def _parse_display_name(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        display_name = _parse_display_name(d.pop("display_name", None))

        def _parse_ended_at(data: object) -> datetime.datetime | None:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                ended_at_type_0 = datetime.datetime.fromisoformat(data)

                return ended_at_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(datetime.datetime | None, data)

        ended_at = _parse_ended_at(d.pop("ended_at", None))

        def _parse_failure(data: object) -> BuildFailure | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                failure_type_0 = BuildFailure.from_dict(data)

                return failure_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(BuildFailure | None, data)

        failure = _parse_failure(d.pop("failure", None))

        id = d.pop("id")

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

        def _parse_result(data: object) -> BuildResult | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                result_type_0 = BuildResult.from_dict(data)

                return result_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(BuildResult | None, data)

        result = _parse_result(d.pop("result", None))

        def _parse_revision_of(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        revision_of = _parse_revision_of(d.pop("revision_of", None))

        source = BuildSource.from_dict(d.pop("source"))

        def _parse_start_deadline_at(data: object) -> datetime.datetime | None:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                start_deadline_at_type_0 = datetime.datetime.fromisoformat(data)

                return start_deadline_at_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(datetime.datetime | None, data)

        start_deadline_at = _parse_start_deadline_at(d.pop("start_deadline_at", None))

        def _parse_started_at(data: object) -> datetime.datetime | None:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                started_at_type_0 = datetime.datetime.fromisoformat(data)

                return started_at_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(datetime.datetime | None, data)

        started_at = _parse_started_at(d.pop("started_at", None))

        def _parse_status(data: object) -> BuildStatus | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                status_type_0 = check_build_status(data)

                return status_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(BuildStatus | str, data)

        status = _parse_status(d.pop("status"))

        tags = cast(list[str], d.pop("tags"))

        def _parse_workspace_id(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        workspace_id = _parse_workspace_id(d.pop("workspace_id", None))

        zone = d.pop("zone")

        build = cls(
            created_at=created_at,
            display_name=display_name,
            ended_at=ended_at,
            failure=failure,
            id=id,
            kind=kind,
            result=result,
            revision_of=revision_of,
            source=source,
            start_deadline_at=start_deadline_at,
            started_at=started_at,
            status=status,
            tags=tags,
            workspace_id=workspace_id,
            zone=zone,
        )

        build.additional_properties = d
        return build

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
