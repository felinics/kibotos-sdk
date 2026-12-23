from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.service_target import ServiceTarget


T = TypeVar("T", bound="CreateWorkspaceSessionRequest")


@_attrs_define
class CreateWorkspaceSessionRequest:
    """Send {} for a session on the current execution.

    Attributes:
        expected_generation (int | Unset): ExpectedGeneration is the generation of the session being renewed. The
            request fails if the workspace has started a new execution since. Example: 12.
        service_targets (list[ServiceTarget] | Unset): ServiceTargets lists the services inside the workspace the
            session may connect to.
    """

    expected_generation: int | Unset = UNSET
    service_targets: list[ServiceTarget] | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        expected_generation = self.expected_generation

        service_targets: list[dict[str, Any]] | Unset = UNSET
        if not isinstance(self.service_targets, Unset):
            service_targets = []
            for service_targets_item_data in self.service_targets:
                service_targets_item = service_targets_item_data.to_dict()
                service_targets.append(service_targets_item)

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if expected_generation is not UNSET:
            field_dict["expected_generation"] = expected_generation
        if service_targets is not UNSET:
            field_dict["service_targets"] = service_targets

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.service_target import ServiceTarget  # noqa: PLC0415

        d = dict(src_dict)
        expected_generation = d.pop("expected_generation", UNSET)

        _service_targets = d.pop("service_targets", UNSET)
        service_targets: list[ServiceTarget] | Unset = UNSET
        if _service_targets is not UNSET:
            service_targets = []
            for service_targets_item_data in _service_targets:
                service_targets_item = ServiceTarget.from_dict(service_targets_item_data)

                service_targets.append(service_targets_item)

        create_workspace_session_request = cls(
            expected_generation=expected_generation,
            service_targets=service_targets,
        )

        return create_workspace_session_request
