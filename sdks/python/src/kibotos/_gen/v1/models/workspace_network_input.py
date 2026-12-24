from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.network_mode import NetworkMode, check_network_mode

if TYPE_CHECKING:
    from ..models.network_egress_rule import NetworkEgressRule
    from ..models.network_resolver_rule import NetworkResolverRule


T = TypeVar("T", bound="WorkspaceNetworkInput")


@_attrs_define(kw_only=True)
class WorkspaceNetworkInput:
    """The complete outbound network policy to set. Fields you omit are cleared, not kept.

    Attributes:
        allow (list[str] | None): IP addresses or CIDR ranges that are always allowed, even when `deny` covers them.
            Private and local ranges stay blocked for traffic that leaves directly. Write them in canonical form: no host
            bits, and IPv6 compressed and in lowercase. Example: ['203.0.113.0/24'].
        deny (list[str] | None): IP addresses or CIDR ranges that are refused, whether traffic would leave directly or
            through an egress. Write them in canonical form: no host bits, and IPv6 compressed and in lowercase. Example:
            ['198.51.100.0/24'].
        drain_seconds (int | None): Deprecated and without effect: connections that change route are cut immediately.
            Still checked to be between 0 and 3600. Example: 60.
        egresses (list[NetworkEgressRule] | None): Destinations to send through an egress. At most one rule.
        expected_revision (int | None): Update the policy only when its current revision equals this value; otherwise
            the request fails with `409 conflict` and nothing changes. Omit it to replace the policy unconditionally. Send
            an `Idempotency-Key` with it so automatic retries are safe. Example: 3.
        mode (NetworkMode | str):
        resolvers (list[NetworkResolverRule] | None): Resolver to use instead of the default DNS. At most one rule.
    """

    mode: NetworkMode | str
    allow: list[str] | None = None
    deny: list[str] | None = None
    drain_seconds: int | None = None
    egresses: list[NetworkEgressRule] | None = None
    expected_revision: int | None = None
    resolvers: list[NetworkResolverRule] | None = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        allow: list[str] | None
        if isinstance(self.allow, list):
            allow = self.allow

        else:
            allow = self.allow

        deny: list[str] | None
        if isinstance(self.deny, list):
            deny = self.deny

        else:
            deny = self.deny

        drain_seconds: int | None
        drain_seconds = self.drain_seconds

        egresses: list[dict[str, Any]] | None
        if isinstance(self.egresses, list):
            egresses = []
            for egresses_type_0_item_data in self.egresses:
                egresses_type_0_item = egresses_type_0_item_data.to_dict()
                egresses.append(egresses_type_0_item)

        else:
            egresses = self.egresses

        expected_revision: int | None
        expected_revision = self.expected_revision

        mode: str
        if isinstance(self.mode, str):
            mode = self.mode
        else:
            mode = self.mode

        resolvers: list[dict[str, Any]] | None
        if isinstance(self.resolvers, list):
            resolvers = []
            for resolvers_type_0_item_data in self.resolvers:
                resolvers_type_0_item = resolvers_type_0_item_data.to_dict()
                resolvers.append(resolvers_type_0_item)

        else:
            resolvers = self.resolvers

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "mode": mode,
            }
        )
        if allow is not None:
            field_dict["allow"] = allow
        if deny is not None:
            field_dict["deny"] = deny
        if drain_seconds is not None:
            field_dict["drain_seconds"] = drain_seconds
        if egresses is not None:
            field_dict["egresses"] = egresses
        if expected_revision is not None:
            field_dict["expected_revision"] = expected_revision
        if resolvers is not None:
            field_dict["resolvers"] = resolvers

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.network_egress_rule import NetworkEgressRule  # noqa: PLC0415
        from ..models.network_resolver_rule import NetworkResolverRule  # noqa: PLC0415

        d = dict(src_dict)

        def _parse_allow(data: object) -> list[str] | None:
            if data is None:
                return data
            try:
                if not isinstance(data, list):
                    raise TypeError()
                allow_type_0 = cast(list[str], data)

                return allow_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(list[str] | None, data)

        allow = _parse_allow(d.pop("allow", None))

        def _parse_deny(data: object) -> list[str] | None:
            if data is None:
                return data
            try:
                if not isinstance(data, list):
                    raise TypeError()
                deny_type_0 = cast(list[str], data)

                return deny_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(list[str] | None, data)

        deny = _parse_deny(d.pop("deny", None))

        def _parse_drain_seconds(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        drain_seconds = _parse_drain_seconds(d.pop("drain_seconds", None))

        def _parse_egresses(data: object) -> list[NetworkEgressRule] | None:
            if data is None:
                return data
            try:
                if not isinstance(data, list):
                    raise TypeError()
                egresses_type_0 = []
                _egresses_type_0 = data
                for egresses_type_0_item_data in _egresses_type_0:
                    egresses_type_0_item = NetworkEgressRule.from_dict(
                        egresses_type_0_item_data
                    )

                    egresses_type_0.append(egresses_type_0_item)

                return egresses_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(list[NetworkEgressRule] | None, data)

        egresses = _parse_egresses(d.pop("egresses", None))

        def _parse_expected_revision(data: object) -> int | None:
            if data is None:
                return data
            return cast(int | None, data)

        expected_revision = _parse_expected_revision(d.pop("expected_revision", None))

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

        def _parse_resolvers(data: object) -> list[NetworkResolverRule] | None:
            if data is None:
                return data
            try:
                if not isinstance(data, list):
                    raise TypeError()
                resolvers_type_0 = []
                _resolvers_type_0 = data
                for resolvers_type_0_item_data in _resolvers_type_0:
                    resolvers_type_0_item = NetworkResolverRule.from_dict(
                        resolvers_type_0_item_data
                    )

                    resolvers_type_0.append(resolvers_type_0_item)

                return resolvers_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(list[NetworkResolverRule] | None, data)

        resolvers = _parse_resolvers(d.pop("resolvers", None))

        workspace_network_input = cls(
            allow=allow,
            deny=deny,
            drain_seconds=drain_seconds,
            egresses=egresses,
            expected_revision=expected_revision,
            mode=mode,
            resolvers=resolvers,
        )

        workspace_network_input.additional_properties = d
        return workspace_network_input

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
