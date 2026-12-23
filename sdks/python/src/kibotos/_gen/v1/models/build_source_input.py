from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.build_source_type import BuildSourceType, check_build_source_type
from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.build_source_input_build_args import BuildSourceInputBuildArgs


T = TypeVar("T", bound="BuildSourceInput")


@_attrs_define
class BuildSourceInput:
    """Where the content of a build comes from. With `archive`, upload a tar archive that contains a Containerfile, then
    start the build. With `image`, an existing image is converted and the build starts by itself.

        Attributes:
            type_ (BuildSourceType | str):
            build_args (BuildSourceInputBuildArgs | Unset): Values of `ARG` instructions. They stay visible in the image, so
                pass secret values in `secrets` instead. Only for an archive.
            containerfile (str | Unset): Path of the Containerfile in the archive. Defaults to `Containerfile` or
                `Dockerfile` at its root. Only for an archive. Example: deploy/Containerfile.
            image (str | Unset): Reference of the image to convert. Required for an image. Example:
                docker.io/library/python:3.12-slim.
            no_cache (bool | Unset): Whether to run every step again. Only for an archive. Default: False.
            target (str | Unset): Stage of the Containerfile to build. Defaults to the last one. Only for an archive.
                Example: runtime.
    """

    type_: BuildSourceType | str
    build_args: BuildSourceInputBuildArgs | Unset = UNSET
    containerfile: str | Unset = UNSET
    image: str | Unset = UNSET
    no_cache: bool | Unset = False
    target: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        type_: str
        if isinstance(self.type_, str):
            type_ = self.type_
        else:
            type_ = self.type_

        build_args: dict[str, Any] | Unset = UNSET
        if not isinstance(self.build_args, Unset):
            build_args = self.build_args.to_dict()

        containerfile = self.containerfile

        image = self.image

        no_cache = self.no_cache

        target = self.target

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "type": type_,
            }
        )
        if build_args is not UNSET:
            field_dict["build_args"] = build_args
        if containerfile is not UNSET:
            field_dict["containerfile"] = containerfile
        if image is not UNSET:
            field_dict["image"] = image
        if no_cache is not UNSET:
            field_dict["no_cache"] = no_cache
        if target is not UNSET:
            field_dict["target"] = target

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.build_source_input_build_args import (
            BuildSourceInputBuildArgs,  # noqa: PLC0415
        )

        d = dict(src_dict)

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

        _build_args = d.pop("build_args", UNSET)
        build_args: BuildSourceInputBuildArgs | Unset
        if isinstance(_build_args, Unset):
            build_args = UNSET
        else:
            build_args = BuildSourceInputBuildArgs.from_dict(_build_args)

        containerfile = d.pop("containerfile", UNSET)

        image = d.pop("image", UNSET)

        no_cache = d.pop("no_cache", UNSET)

        target = d.pop("target", UNSET)

        build_source_input = cls(
            type_=type_,
            build_args=build_args,
            containerfile=containerfile,
            image=image,
            no_cache=no_cache,
            target=target,
        )

        build_source_input.additional_properties = d
        return build_source_input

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
