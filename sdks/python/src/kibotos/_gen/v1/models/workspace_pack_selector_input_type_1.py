from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="WorkspacePackSelectorInputType1")


@_attrs_define
class WorkspacePackSelectorInputType1:
    """
    Attributes:
        id (str): Identifier of the Pack.
        revision (str | Unset): Exact revision to use. It cannot be combined with `tag`.
        tag (str | Unset): Tag to follow. Each start requested through the API uses the revision the tag points to then.
            It cannot be combined with `revision`. Defaults to `latest`.
    """

    id: str
    revision: str | Unset = UNSET
    tag: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        id = self.id

        revision = self.revision

        tag = self.tag

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "id": id,
            }
        )
        if revision is not UNSET:
            field_dict["revision"] = revision
        if tag is not UNSET:
            field_dict["tag"] = tag

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        id = d.pop("id")

        revision = d.pop("revision", UNSET)

        tag = d.pop("tag", UNSET)

        workspace_pack_selector_input_type_1 = cls(
            id=id,
            revision=revision,
            tag=tag,
        )

        return workspace_pack_selector_input_type_1
