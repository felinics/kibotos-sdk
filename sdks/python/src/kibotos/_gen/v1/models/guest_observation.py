from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.guest_condition import GuestCondition, check_guest_condition
from ..models.guest_memory_condition import (
    GuestMemoryCondition,
    check_guest_memory_condition,
)

if TYPE_CHECKING:
    from ..models.guest_default_account import GuestDefaultAccount
    from ..models.guest_memory_kill import GuestMemoryKill
    from ..models.guest_process_limits import GuestProcessLimits
    from ..models.guest_tmpfs_usage import GuestTmpfsUsage


T = TypeVar("T", bound="GuestObservation")


@_attrs_define(kw_only=True)
class GuestObservation:
    """Health of the system inside a workspace.

    Attributes:
        condition (GuestCondition | str):
        default_account (GuestDefaultAccount | None): Whether the account that processes run as by default can be used.
            Null when not known.
        error (None | str): Explanation of the latest failed health check. Null while the system answers.
        latest_memory_kill (GuestMemoryKill | None): The latest time processes were ended to free memory. Null when that
            has not happened.
        memory_condition (GuestMemoryCondition | None | str): Whether processes are short of memory. Null when not
            known, for example while the system does not answer.
        memory_kill_count (int): How many times processes were ended to free memory since the latest start.
        memory_saturated_since (datetime.datetime | None): When processes became short of memory. Null unless
            `memory_condition` is `saturated`.
        observed_at (datetime.datetime): When this report was recorded.
        process_limits (GuestProcessLimits | None): How often processes reached a limit since the latest start. Null
            when not known.
        tmpfs (list[GuestTmpfsUsage]): Usage of the file systems kept in memory, such as `/tmp`. Empty when not known.
        unresponsive_since (datetime.datetime | None): When the system stopped answering. Null while it answers.
    """

    condition: GuestCondition | str
    memory_kill_count: int
    observed_at: datetime.datetime
    tmpfs: list[GuestTmpfsUsage]
    default_account: GuestDefaultAccount | None = None
    error: None | str = None
    latest_memory_kill: GuestMemoryKill | None = None
    memory_condition: GuestMemoryCondition | None | str = None
    memory_saturated_since: datetime.datetime | None = None
    process_limits: GuestProcessLimits | None = None
    unresponsive_since: datetime.datetime | None = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.guest_default_account import GuestDefaultAccount  # noqa: PLC0415
        from ..models.guest_memory_kill import GuestMemoryKill  # noqa: PLC0415
        from ..models.guest_process_limits import GuestProcessLimits  # noqa: PLC0415

        condition: str
        if isinstance(self.condition, str):
            condition = self.condition
        else:
            condition = self.condition

        default_account: dict[str, Any] | None
        if isinstance(self.default_account, GuestDefaultAccount):
            default_account = self.default_account.to_dict()
        else:
            default_account = self.default_account

        error: None | str
        error = self.error

        latest_memory_kill: dict[str, Any] | None
        if isinstance(self.latest_memory_kill, GuestMemoryKill):
            latest_memory_kill = self.latest_memory_kill.to_dict()
        else:
            latest_memory_kill = self.latest_memory_kill

        memory_condition: None | str
        if isinstance(self.memory_condition, str):
            memory_condition = self.memory_condition
        else:
            memory_condition = self.memory_condition

        memory_kill_count = self.memory_kill_count

        memory_saturated_since: None | str
        if isinstance(self.memory_saturated_since, datetime.datetime):
            memory_saturated_since = self.memory_saturated_since.isoformat()
        else:
            memory_saturated_since = self.memory_saturated_since

        observed_at = self.observed_at.isoformat()

        process_limits: dict[str, Any] | None
        if isinstance(self.process_limits, GuestProcessLimits):
            process_limits = self.process_limits.to_dict()
        else:
            process_limits = self.process_limits

        tmpfs = []
        for tmpfs_item_data in self.tmpfs:
            tmpfs_item = tmpfs_item_data.to_dict()
            tmpfs.append(tmpfs_item)

        unresponsive_since: None | str
        if isinstance(self.unresponsive_since, datetime.datetime):
            unresponsive_since = self.unresponsive_since.isoformat()
        else:
            unresponsive_since = self.unresponsive_since

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "condition": condition,
                "memory_kill_count": memory_kill_count,
                "observed_at": observed_at,
                "tmpfs": tmpfs,
            }
        )
        if default_account is not None:
            field_dict["default_account"] = default_account
        if error is not None:
            field_dict["error"] = error
        if latest_memory_kill is not None:
            field_dict["latest_memory_kill"] = latest_memory_kill
        if memory_condition is not None:
            field_dict["memory_condition"] = memory_condition
        if memory_saturated_since is not None:
            field_dict["memory_saturated_since"] = memory_saturated_since
        if process_limits is not None:
            field_dict["process_limits"] = process_limits
        if unresponsive_since is not None:
            field_dict["unresponsive_since"] = unresponsive_since

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.guest_default_account import GuestDefaultAccount  # noqa: PLC0415
        from ..models.guest_memory_kill import GuestMemoryKill  # noqa: PLC0415
        from ..models.guest_process_limits import GuestProcessLimits  # noqa: PLC0415
        from ..models.guest_tmpfs_usage import GuestTmpfsUsage  # noqa: PLC0415

        d = dict(src_dict)

        def _parse_condition(data: object) -> GuestCondition | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                condition_type_0 = check_guest_condition(data)

                return condition_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(GuestCondition | str, data)

        condition = _parse_condition(d.pop("condition"))

        def _parse_default_account(data: object) -> GuestDefaultAccount | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                default_account_type_0 = GuestDefaultAccount.from_dict(data)

                return default_account_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(GuestDefaultAccount | None, data)

        default_account = _parse_default_account(d.pop("default_account", None))

        def _parse_error(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        error = _parse_error(d.pop("error", None))

        def _parse_latest_memory_kill(data: object) -> GuestMemoryKill | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                latest_memory_kill_type_0 = GuestMemoryKill.from_dict(data)

                return latest_memory_kill_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(GuestMemoryKill | None, data)

        latest_memory_kill = _parse_latest_memory_kill(
            d.pop("latest_memory_kill", None)
        )

        def _parse_memory_condition(data: object) -> GuestMemoryCondition | None | str:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                memory_condition_type_0_type_0 = check_guest_memory_condition(data)

                return memory_condition_type_0_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(GuestMemoryCondition | None | str, data)

        memory_condition = _parse_memory_condition(d.pop("memory_condition", None))

        memory_kill_count = d.pop("memory_kill_count")

        def _parse_memory_saturated_since(data: object) -> datetime.datetime | None:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                memory_saturated_since_type_0 = datetime.datetime.fromisoformat(data)

                return memory_saturated_since_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(datetime.datetime | None, data)

        memory_saturated_since = _parse_memory_saturated_since(
            d.pop("memory_saturated_since", None)
        )

        observed_at = datetime.datetime.fromisoformat(d.pop("observed_at"))

        def _parse_process_limits(data: object) -> GuestProcessLimits | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                process_limits_type_0 = GuestProcessLimits.from_dict(data)

                return process_limits_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(GuestProcessLimits | None, data)

        process_limits = _parse_process_limits(d.pop("process_limits", None))

        tmpfs = []
        _tmpfs = d.pop("tmpfs")
        for tmpfs_item_data in _tmpfs:
            tmpfs_item = GuestTmpfsUsage.from_dict(tmpfs_item_data)

            tmpfs.append(tmpfs_item)

        def _parse_unresponsive_since(data: object) -> datetime.datetime | None:
            if data is None:
                return data
            try:
                if not isinstance(data, str):
                    raise TypeError()
                unresponsive_since_type_0 = datetime.datetime.fromisoformat(data)

                return unresponsive_since_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(datetime.datetime | None, data)

        unresponsive_since = _parse_unresponsive_since(
            d.pop("unresponsive_since", None)
        )

        guest_observation = cls(
            condition=condition,
            default_account=default_account,
            error=error,
            latest_memory_kill=latest_memory_kill,
            memory_condition=memory_condition,
            memory_kill_count=memory_kill_count,
            memory_saturated_since=memory_saturated_since,
            observed_at=observed_at,
            process_limits=process_limits,
            tmpfs=tmpfs,
            unresponsive_since=unresponsive_since,
        )

        guest_observation.additional_properties = d
        return guest_observation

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
