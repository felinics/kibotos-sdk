from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.network_resolver_path import NetworkResolverPath


T = TypeVar("T", bound="NetworkResolverRule")


@_attrs_define(kw_only=True)
class NetworkResolverRule:
    """Sends the DNS queries of a workspace to a resolver. When it does not answer, queries fail; the default DNS is not
    used.

        Attributes:
            path (NetworkResolverPath): How DNS queries reach the resolver.
            resolver_id (str): Resolver in the same zone and organization as the workspace. Example:
                rsv_01jd8k3m9qv7x2n4p6r8t0w2z2.
    """

    path: NetworkResolverPath
    resolver_id: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        path = self.path.to_dict()

        resolver_id = self.resolver_id

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "path": path,
                "resolver_id": resolver_id,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.network_resolver_path import NetworkResolverPath  # noqa: PLC0415

        d = dict(src_dict)
        path = NetworkResolverPath.from_dict(d.pop("path"))

        resolver_id = d.pop("resolver_id")

        network_resolver_rule = cls(
            path=path,
            resolver_id=resolver_id,
        )

        network_resolver_rule.additional_properties = d
        return network_resolver_rule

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
