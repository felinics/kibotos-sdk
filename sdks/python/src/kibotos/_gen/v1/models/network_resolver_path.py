from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.resolver_path_type import ResolverPathType, check_resolver_path_type
from ..types import UNSET, Unset

T = TypeVar("T", bound="NetworkResolverPath")


@_attrs_define
class NetworkResolverPath:
    """How DNS queries reach the resolver.

    Attributes:
        type_ (ResolverPathType | str):
        egress_id (str | Unset): Egress that carries the queries. Present only when `type` is `egress`, and required
            then. It must be the one listed in `egresses` of the same policy, with `udp_enabled` on for a `udp` resolver.
            Example: egr_01jd8k3m9qv7x2n4p6r8t0w2z1.
    """

    type_: ResolverPathType | str
    egress_id: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        type_: str
        if isinstance(self.type_, str):
            type_ = self.type_
        else:
            type_ = self.type_

        egress_id = self.egress_id

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "type": type_,
            }
        )
        if egress_id is not UNSET:
            field_dict["egress_id"] = egress_id

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_type_(data: object) -> ResolverPathType | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                type_type_0 = check_resolver_path_type(data)

                return type_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(ResolverPathType | str, data)

        type_ = _parse_type_(d.pop("type"))

        egress_id = d.pop("egress_id", UNSET)

        network_resolver_path = cls(
            type_=type_,
            egress_id=egress_id,
        )

        network_resolver_path.additional_properties = d
        return network_resolver_path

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
