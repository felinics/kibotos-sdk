from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.egress import Egress


T = TypeVar("T", bound="EgressPage")


@_attrs_define(kw_only=True)
class EgressPage:
    """One page of egresses, ordered by zone and then from oldest to newest.

    Attributes:
        data (list[Egress]): Egresses on this page. There can be fewer than `limit` although more pages follow.
        next_page_token (None | str): Pass it as `page_token`, with the same filters, to get the next page. Null on the
            last page.
        unavailable_zones (list[str]): Zones that could not be reached. Their egresses are missing from the list; an
            empty array means the list is complete.
    """

    data: list[Egress]
    unavailable_zones: list[str]
    next_page_token: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        data = []
        for data_item_data in self.data:
            data_item = data_item_data.to_dict()
            data.append(data_item)

        next_page_token: None | str
        next_page_token = self.next_page_token

        unavailable_zones = self.unavailable_zones

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "data": data,
                "unavailable_zones": unavailable_zones,
            }
        )
        if next_page_token is not None:
            field_dict["next_page_token"] = next_page_token

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.egress import Egress  # noqa: PLC0415

        d = dict(src_dict)
        data = []
        _data = d.pop("data")
        for data_item_data in _data:
            data_item = Egress.from_dict(data_item_data)

            data.append(data_item)

        def _parse_next_page_token(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        next_page_token = _parse_next_page_token(d.pop("next_page_token", None))

        unavailable_zones = cast(list[str], d.pop("unavailable_zones"))

        egress_page = cls(
            data=data,
            next_page_token=next_page_token,
            unavailable_zones=unavailable_zones,
        )

        egress_page.additional_properties = d
        return egress_page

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
