from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

T = TypeVar("T", bound="NetworkEgressRule")


@_attrs_define(kw_only=True)
class NetworkEgressRule:
    """Sends traffic to some destinations through an egress. Other traffic leaves directly.

    Attributes:
        destinations (list[str]): 1 to 256 IP addresses or CIDR ranges in canonical form. Private ranges are allowed.
            Traffic the egress cannot forward fails; it never leaves directly instead. Example: ['10.0.0.0/8'].
        egress_id (str): Egress in the same zone and organization as the workspace. A WireGuard egress can serve only
            one workspace. Example: egr_01jd8k3m9qv7x2n4p6r8t0w2z1.
    """

    destinations: list[str]
    egress_id: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        destinations = self.destinations

        egress_id = self.egress_id

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "destinations": destinations,
                "egress_id": egress_id,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        destinations = cast(list[str], d.pop("destinations"))

        egress_id = d.pop("egress_id")

        network_egress_rule = cls(
            destinations=destinations,
            egress_id=egress_id,
        )

        network_egress_rule.additional_properties = d
        return network_egress_rule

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
