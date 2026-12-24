from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import Any, TypeVar, cast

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

T = TypeVar("T", bound="PackRevision")


@_attrs_define(kw_only=True)
class PackRevision:
    """One immutable version of a Pack.

    Attributes:
        architecture (str): The only entry of `architectures`. Empty when there are several; read `architectures`
            instead.
        architectures (list[str]): CPU architectures the revision runs on.
        delivery_reason (None | str): Why `delivery_state` is not `ready`: `capability_mismatch` when nothing in the
            zone meets the requirements of the Pack, `no_supported_path` when the image must be registered again,
            `observation_stale` when nothing is known now. Null when there is no reason to report.
        delivery_state (RevisionDeliveryState | str):
        guest_requirements (list[str]): Capabilities the template must provide for the Pack to work.
        id (str): Identifier of the revision.
        pack_id (str): Identifier of the Pack.
        provided_capabilities (list[str]): Capabilities the Pack adds to a workspace, such as `desktop.v1` for a desktop
            environment.
        published_at (datetime.datetime): When the revision was registered.
        selection_reason (None | str): Why the revision cannot be selected: `admin_disabled` when an administrator
            disabled it. Null otherwise.
        selection_state (RevisionSelectionState | str):
        version (str): Version the publisher gave the revision. Empty when there is none.
        zones (list[str]): Zones that have the revision.
    """

    architecture: str
    architectures: list[str]
    delivery_state: RevisionDeliveryState | str
    guest_requirements: list[str]
    id: str
    pack_id: str
    provided_capabilities: list[str]
    published_at: datetime.datetime
    selection_state: RevisionSelectionState | str
    version: str
    zones: list[str]
    delivery_reason: None | str = None
    selection_reason: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        architecture = self.architecture

        architectures = self.architectures

        delivery_reason: None | str
        delivery_reason = self.delivery_reason

        delivery_state: str
        if isinstance(self.delivery_state, str):
            delivery_state = self.delivery_state
        else:
            delivery_state = self.delivery_state

        guest_requirements = self.guest_requirements

        id = self.id

        pack_id = self.pack_id

        provided_capabilities = self.provided_capabilities

        published_at = self.published_at.isoformat()

        selection_reason: None | str
        selection_reason = self.selection_reason

        selection_state: str
        if isinstance(self.selection_state, str):
            selection_state = self.selection_state
        else:
            selection_state = self.selection_state

        version = self.version

        zones = self.zones

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "architecture": architecture,
                "architectures": architectures,
                "delivery_state": delivery_state,
                "guest_requirements": guest_requirements,
                "id": id,
                "pack_id": pack_id,
                "provided_capabilities": provided_capabilities,
                "published_at": published_at,
                "selection_state": selection_state,
                "version": version,
                "zones": zones,
            }
        )
        if delivery_reason is not None:
            field_dict["delivery_reason"] = delivery_reason
        if selection_reason is not None:
            field_dict["selection_reason"] = selection_reason

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        architecture = d.pop("architecture")

        architectures = cast(list[str], d.pop("architectures"))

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

        guest_requirements = cast(list[str], d.pop("guest_requirements"))

        id = d.pop("id")

        pack_id = d.pop("pack_id")

        provided_capabilities = cast(list[str], d.pop("provided_capabilities"))

        published_at = datetime.datetime.fromisoformat(d.pop("published_at"))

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

        version = d.pop("version")

        zones = cast(list[str], d.pop("zones"))

        pack_revision = cls(
            architecture=architecture,
            architectures=architectures,
            delivery_reason=delivery_reason,
            delivery_state=delivery_state,
            guest_requirements=guest_requirements,
            id=id,
            pack_id=pack_id,
            provided_capabilities=provided_capabilities,
            published_at=published_at,
            selection_reason=selection_reason,
            selection_state=selection_state,
            version=version,
            zones=zones,
        )

        pack_revision.additional_properties = d
        return pack_revision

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
