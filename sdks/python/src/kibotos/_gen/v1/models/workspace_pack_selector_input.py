from __future__ import annotations

from collections.abc import Mapping
from typing import Any, TypeVar, cast

from attrs import define as _attrs_define

T = TypeVar("T", bound="WorkspacePackSelectorInput")


@_attrs_define(kw_only=True)
class WorkspacePackSelectorInput:
    """
    Attributes:
        id (str): Identifier of the Pack.
        revision (None | str): Exact revision to use. It cannot be combined with `tag`.
        tag (None | str): Tag to follow. Each start requested through the API uses the revision the tag points to then.
            It cannot be combined with `revision`. Defaults to `latest`.
    """

    id: str
    revision: None | str = None
    tag: None | str = None

    def to_dict(self) -> dict[str, Any]:
        id = self.id

        revision: None | str
        revision = self.revision

        tag: None | str
        tag = self.tag

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "id": id,
            }
        )
        if revision is not None:
            field_dict["revision"] = revision
        if tag is not None:
            field_dict["tag"] = tag

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        d = dict(src_dict)
        id = d.pop("id")

        def _parse_revision(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        revision = _parse_revision(d.pop("revision", None))

        def _parse_tag(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        tag = _parse_tag(d.pop("tag", None))

        workspace_pack_selector_input = cls(
            id=id,
            revision=revision,
            tag=tag,
        )

        return workspace_pack_selector_input
