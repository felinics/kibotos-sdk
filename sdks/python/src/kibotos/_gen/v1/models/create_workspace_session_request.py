from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define

if TYPE_CHECKING:
    from ..models.service_target import ServiceTarget


T = TypeVar("T", bound="CreateWorkspaceSessionRequest")


@_attrs_define(kw_only=True)
class CreateWorkspaceSessionRequest:
    """Send {} for a session on the current execution.

    Attributes:
        expected_generation (int | None): ExpectedGeneration is the generation of the session being renewed. The request
            fails if the workspace has started a new execution since. Example: 12.
        service_targets (list[ServiceTarget] | None): ServiceTargets lists the services inside the workspace the session
            may connect to.
    """

    expected_generation: int | None = None
    service_targets: list[ServiceTarget] | None = None

    def to_dict(self) -> dict[str, Any]:
        expected_generation: int | None
        expected_generation = self.expected_generation

        service_targets: list[dict[str, Any]] | None
        if isinstance(self.service_targets, list):
            service_targets = []
            for service_targets_type_0_item_data in self.service_targets:
                service_targets_type_0_item = service_targets_type_0_item_data.to_dict()
                service_targets.append(service_targets_type_0_item)

        else:
            service_targets = self.service_targets

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if expected_generation is not None:
            field_dict["expected_generation"] = expected_generation
        if service_targets is not None:
            field_dict["service_targets"] = service_targets

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.service_target import ServiceTarget  # noqa: PLC0415

        d = dict(src_dict)

        def _parse_expected_generation(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        expected_generation = _parse_expected_generation(d.pop("expected_generation", None))

        def _parse_service_targets(data: object) -> list[ServiceTarget] | None:
            if data is None:
                return data
            try:
                if not isinstance(data, list):
                    raise TypeError()
                service_targets_type_0 = []
                _service_targets_type_0 = data
                for service_targets_type_0_item_data in _service_targets_type_0:
                    service_targets_type_0_item = ServiceTarget.from_dict(
                        service_targets_type_0_item_data
                    )

                    service_targets_type_0.append(service_targets_type_0_item)

                return service_targets_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(list[ServiceTarget] | None, data)

        service_targets = _parse_service_targets(d.pop("service_targets", None))

        create_workspace_session_request = cls(
            expected_generation=expected_generation,
            service_targets=service_targets,
        )

        return create_workspace_session_request
