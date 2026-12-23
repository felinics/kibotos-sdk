from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.build_source_type import BuildSourceType, check_build_source_type

if TYPE_CHECKING:
    from ..models.build_source_input_build_args_type_0 import BuildSourceInputBuildArgsType0


T = TypeVar("T", bound="BuildSourceInput")


@_attrs_define(kw_only=True)
class BuildSourceInput:
    """Where the content of a build comes from. With `archive`, upload a tar archive that contains a Containerfile, then
    start the build. With `image`, an existing image is converted and the build starts by itself.

        Attributes:
            build_args (BuildSourceInputBuildArgsType0 | None): Values of `ARG` instructions. They stay visible in the
                image, so pass secret values in `secrets` instead. Only for an archive.
            containerfile (None | str): Path of the Containerfile in the archive. Defaults to `Containerfile` or
                `Dockerfile` at its root. Only for an archive. Example: deploy/Containerfile.
            image (None | str): Reference of the image to convert. Required for an image. Example:
                docker.io/library/python:3.12-slim.
            no_cache (bool | None): Whether to run every step again. Only for an archive.
            target (None | str): Stage of the Containerfile to build. Defaults to the last one. Only for an archive.
                Example: runtime.
            type_ (BuildSourceType | str):
    """

    type_: BuildSourceType | str
    build_args: BuildSourceInputBuildArgsType0 | None = None
    containerfile: None | str = None
    image: None | str = None
    no_cache: bool | None = None
    target: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        from ..models.build_source_input_build_args_type_0 import (
            BuildSourceInputBuildArgsType0,  # noqa: PLC0415
        )

        build_args: dict[str, Any] | None
        if isinstance(self.build_args, BuildSourceInputBuildArgsType0):
            build_args = self.build_args.to_dict()
        else:
            build_args = self.build_args

        containerfile: None | str
        containerfile = self.containerfile

        image: None | str
        image = self.image

        no_cache: bool | None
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
                "type": type_,
            }
        )
        if build_args is not None:
            field_dict["build_args"] = build_args
        if containerfile is not None:
            field_dict["containerfile"] = containerfile
        if image is not None:
            field_dict["image"] = image
        if no_cache is not None:
            field_dict["no_cache"] = no_cache
        if target is not None:
            field_dict["target"] = target

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.build_source_input_build_args_type_0 import (
            BuildSourceInputBuildArgsType0,  # noqa: PLC0415
        )

        d = dict(src_dict)

        def _parse_build_args(data: object) -> BuildSourceInputBuildArgsType0 | None:
            if data is None:
                return data
            try:
                if not isinstance(data, dict):
                    raise TypeError()
                build_args_type_0 = BuildSourceInputBuildArgsType0.from_dict(data)

                return build_args_type_0
            except (TypeError, ValueError, AttributeError, KeyError):
                pass
            return cast(BuildSourceInputBuildArgsType0 | None, data)

        build_args = _parse_build_args(d.pop("build_args", None))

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

        def _parse_no_cache(data: object) -> bool | None:
            if data is None:
                return data
            return cast(bool | None, data)

        no_cache = _parse_no_cache(d.pop("no_cache", None))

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

        build_source_input = cls(
            build_args=build_args,
            containerfile=containerfile,
            image=image,
            no_cache=no_cache,
            target=target,
            type_=type_,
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
