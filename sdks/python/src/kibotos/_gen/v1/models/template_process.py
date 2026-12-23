from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar, cast

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.template_process_env import TemplateProcessEnv


T = TypeVar("T", bound="TemplateProcess")


@_attrs_define(kw_only=True)
class TemplateProcess:
    """Settings for processes started from a revision. Not reported at present: `env` is empty, `shell` is an empty string,
    and `user` and `working_dir` are null.

        Attributes:
            env (TemplateProcessEnv): Environment variables that processes start with.
            shell (str): Path of the shell that runs commands. Empty when not reported.
            user (None | str): Account that processes run as. Null when not reported.
            working_dir (None | str): Directory that processes start in. Null when not reported.
    """

    env: TemplateProcessEnv
    shell: str
    user: None | str = None
    working_dir: None | str = None
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        env = self.env.to_dict()

        shell = self.shell

        user: None | str
        user = self.user

        working_dir: None | str
        working_dir = self.working_dir

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "env": env,
                "shell": shell,
            }
        )
        if user is not None:
            field_dict["user"] = user
        if working_dir is not None:
            field_dict["working_dir"] = working_dir

        return field_dict

    @classmethod
    def from_dict(cls: type[T], src_dict: Mapping[str, Any]) -> T:
        from ..models.template_process_env import TemplateProcessEnv  # noqa: PLC0415

        d = dict(src_dict)
        env = TemplateProcessEnv.from_dict(d.pop("env"))

        shell = d.pop("shell")

        def _parse_user(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        user = _parse_user(d.pop("user", None))

        def _parse_working_dir(data: object) -> None | str:
            if data is None:
                return data
            return cast(None | str, data)

        working_dir = _parse_working_dir(d.pop("working_dir", None))

        template_process = cls(
            env=env,
            shell=shell,
            user=user,
            working_dir=working_dir,
        )

        template_process.additional_properties = d
        return template_process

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
