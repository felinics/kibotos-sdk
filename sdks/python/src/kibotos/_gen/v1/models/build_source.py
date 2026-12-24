from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.build_source_type import BuildSourceType, check_build_source_type

if TYPE_CHECKING:
    from ..models.build_source_build_args import BuildSourceBuildArgs


T = TypeVar("T", bound="BuildSource")


@_attrs_define(kw_only=True)
class BuildSource:
    """Where the content of a build comes from.

    Attributes:
        build_args (BuildSourceBuildArgs): Values of `ARG` instructions.
        containerfile (None | str): Path of the Containerfile in the archive. Null when it is looked up at the root.
            Example: deploy/Containerfile.
        image (None | str): Reference of the image that is converted. Null for an archive. Example:
            docker.io/library/python:3.12-slim.
        no_cache (bool): Whether every step runs again. Example: False.
        target (None | str): Stage to build. Null for the last one. Example: runtime.
        type_ (BuildSourceType | str):
    """

    build_args: BuildSourceBuildArgs
    no_cache: bool
    type_: BuildSourceType | str
    containerfile: None | str = None
    image: None | str = None
    target: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        build_args = self.build_args.to_dict()

        containerfile: None | str
        containerfile = self.containerfile

        image: None | str
        image = self.image

        no_cache = self.no_cache

        target: None | str
        target = self.target

        type_: str
        if isinstance(self.type_, str):
            type_ = self.type_
        else:
            type_ = self.type_

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "build_args": build_args,
                "no_cache": no_cache,
                "type": type_,
            }
        )
        if containerfile is not None:
            field_dict["containerfile"] = containerfile
        if image is not None:
            field_dict["image"] = image
        if target is not None:
            field_dict["target"] = target

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.build_source_build_args import (
            BuildSourceBuildArgs,  # noqa: PLC0415
        )

        d = dict(src_dict)
        build_args = BuildSourceBuildArgs.from_dict(d.pop("build_args"))

        def _parse_containerfile(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        containerfile = _parse_containerfile(d.pop("containerfile", None))

        def _parse_image(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        image = _parse_image(d.pop("image", None))

        no_cache = d.pop("no_cache")

        def _parse_target(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        target = _parse_target(d.pop("target", None))

        def _parse_type_(data: object) -> BuildSourceType | str:
            try:
                if not isinstance(data, str):
                    raise TypeError()
                type_type_0 = check_build_source_type(data)

                return type_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(BuildSourceType | str, data)

        type_ = _parse_type_(d.pop("type"))

        build_source = cls(
            build_args=build_args,
            containerfile=containerfile,
            image=image,
            no_cache=no_cache,
            target=target,
            type_=type_,
        )

        build_source.additional_properties = d
        return build_source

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
