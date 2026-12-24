from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.zone_status import ZoneStatus, check_zone_status

T = TypeVar("T", bound="Zone")


@_attrs_define(kw_only=True)
class Zone:
    """An availability zone. Resources are created in one zone and stay there.

    Attributes:
        country (None | str): Country or territory as an ISO 3166-1 alpha-2 code. Null when not specified. Example: JP.
        default (bool): Whether this is the zone used when a request to create a resource names none. No zone is the
            default when the API key may not use the default zone of the organization; name a zone in every such request
            then. Example: True.
        description (None | str): Short description, such as the location. Null when there is none. Example: Tokyo,
            Japan.
        display_name (str): Name to show to people. Example: Global 1.
        id (str): Identifier of the zone, as used in every `zone` field and parameter. Example: global-1.
        region (str): Region the zone belongs to. Example: global.
        status (str | ZoneStatus):
    """

    default: bool
    display_name: str
    id: str
    region: str
    status: str | ZoneStatus
    country: None | str = None
    description: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        country: None | str
        country = self.country

        default = self.default

        description: None | str
        description = self.description

        display_name = self.display_name

        id = self.id

        region = self.region

        status: str
        if isinstance(self.status, str):
            status = self.status
        else:
            status = self.status

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "default": default,
                "display_name": display_name,
                "id": id,
                "region": region,
                "status": status,
            }
        )
        if country is not None:
            field_dict["country"] = country
        if description is not None:
            field_dict["description"] = description

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)

        def _parse_country(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        country = _parse_country(d.pop("country", None))

        default = d.pop("default")

        def _parse_description(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        description = _parse_description(d.pop("description", None))

        display_name = d.pop("display_name")

        id = d.pop("id")

        region = d.pop("region")

        def _parse_status(data: object) -> str | ZoneStatus:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                status_type_0 = check_zone_status(data)

                return status_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(str | ZoneStatus, data)

        status = _parse_status(d.pop("status"))

        zone = cls(
            country=country,
            default=default,
            description=description,
            display_name=display_name,
            id=id,
            region=region,
            status=status,
        )

        zone.additional_properties = d
        return zone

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
