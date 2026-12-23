from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.network_mode import NetworkMode, check_network_mode

if TYPE_CHECKING:
    from ..models.network_egress_rule import NetworkEgressRule
    from ..models.network_resolver_rule import NetworkResolverRule


T = TypeVar("T", bound="WorkspaceNetwork")


@_attrs_define(kw_only=True)
class WorkspaceNetwork:
    """Outbound network policy of a workspace.

    Attributes:
        allow (list[str]): IP addresses or CIDR ranges that are always allowed, even when `deny` covers them. Private
            and local ranges stay blocked for traffic that leaves directly. Example: ['203.0.113.0/24'].
        applied (bool | None): Whether the running workspace has confirmed this policy. False right after a change and
            when applying it failed. Null while the workspace is not running.
        deny (list[str]): IP addresses or CIDR ranges that are refused, whether traffic would leave directly or through
            an egress. Example: ['198.51.100.0/24'].
        egresses (list[NetworkEgressRule]): Destinations that are sent through an egress. At most one rule; empty when
            all traffic leaves directly.
        mode (NetworkMode | str):
        resolvers (list[NetworkResolverRule]): Resolver that answers the DNS queries of the workspace. At most one rule;
            empty when the default DNS is used.
        revision (int | None): Revision of the network policy. It changes on every policy update. Pass it as
            `expected_revision` to update the policy only if nobody changed it since you read it. It is null when the
            workspace has no stored policy yet; omit `expected_revision` then. Example: 3.
    """

    allow: list[str]
    deny: list[str]
    egresses: list[NetworkEgressRule]
    mode: NetworkMode | str
    resolvers: list[NetworkResolverRule]
    applied: bool | None = None
    revision: int | None = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        allow = self.allow

        applied: bool | None
        applied = self.applied

        deny = self.deny

        egresses = []
        for egresses_item_data in self.egresses:
            egresses_item = egresses_item_data.to_dict()
            egresses.append(egresses_item)

        mode: str
        if isinstance(self.mode, str):
            mode = self.mode
        else:
            mode = self.mode

        resolvers = []
        for resolvers_item_data in self.resolvers:
            resolvers_item = resolvers_item_data.to_dict()
            resolvers.append(resolvers_item)

        revision: int | None
        revision = self.revision

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "allow": allow,
                "deny": deny,
                "egresses": egresses,
                "mode": mode,
                "resolvers": resolvers,
            }
        )
        if applied is not None:
            field_dict["applied"] = applied
        if revision is not None:
            field_dict["revision"] = revision

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.network_egress_rule import NetworkEgressRule  # noqa: PLC0415
        from ..models.network_resolver_rule import NetworkResolverRule  # noqa: PLC0415

        d = dict(src_dict)
        allow = cast(list[str], d.pop("allow"))

        def _parse_applied(data: object) -> bool | None:
            if data is None:
                return data
            return cast(bool | None, data)

        applied = _parse_applied(d.pop("applied", None))

        deny = cast(list[str], d.pop("deny"))

        egresses = []
        _egresses = d.pop("egresses")
        for egresses_item_data in _egresses:
            egresses_item = NetworkEgressRule.from_dict(egresses_item_data)

            egresses.append(egresses_item)

        def _parse_mode(data: object) -> NetworkMode | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                mode_type_0 = check_network_mode(data)

                return mode_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(NetworkMode | str, data)

        mode = _parse_mode(d.pop("mode"))

        resolvers = []
        _resolvers = d.pop("resolvers")
        for resolvers_item_data in _resolvers:
            resolvers_item = NetworkResolverRule.from_dict(resolvers_item_data)

            resolvers.append(resolvers_item)

        def _parse_revision(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        revision = _parse_revision(d.pop("revision", None))

        workspace_network = cls(
            allow=allow,
            applied=applied,
            deny=deny,
            egresses=egresses,
            mode=mode,
            resolvers=resolvers,
            revision=revision,
        )

        workspace_network.additional_properties = d
        return workspace_network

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
