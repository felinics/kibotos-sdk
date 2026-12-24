"""Between what callers pass and the generated types. No I/O."""

from __future__ import annotations

import inspect
import uuid
from collections.abc import Callable, Mapping
from typing import Any, Final, ParamSpec, Protocol, Self, TypeAlias, TypeVar

from ._gen.v1.models.error_response import ErrorResponse
from ._gen.v1.types import UNSET, Unset

T = TypeVar("T")
T_co = TypeVar("T_co", covariant=True)
P = ParamSpec("P")

JSONObject: TypeAlias = Mapping[str, Any]


class Omit:
    """The type of ``OMIT``, the default of arguments for which None has a meaning."""

    def __repr__(self) -> str:
        return "OMIT"


OMIT: Final = Omit()


class Model(Protocol):
    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self: ...


M = TypeVar("M", bound=Model)


def model(kind: type[M], value: M | JSONObject) -> M:
    """The value as an object of the generated type. A dict is converted."""
    if not isinstance(value, Mapping):
        return value
    try:
        return kind.from_dict(value)
    except KeyError as error:
        raise TypeError(f"{kind.__name__} needs the key {error.args[0]!r}") from None


def optional(kind: type[M], value: M | JSONObject | None) -> M | None:
    return None if value is None else model(kind, value)


def given(value: T | None) -> T | Unset:
    """None as the generated functions spell an absent parameter."""
    return UNSET if value is None else value


def nullable(value: T | Omit | None) -> T | Unset | None:
    """An argument for which None clears the value and OMIT leaves it alone."""
    return UNSET if isinstance(value, Omit) else value


def request_key(idempotency_key: str | None) -> str:
    """Every attempt of a request has the same key, so that the server carries it out once."""
    return idempotency_key if idempotency_key is not None else str(uuid.uuid4())


class Operation(Protocol[P, T_co]):
    """A module of ``kibotos.api``."""

    @property
    def _get_kwargs(self) -> Callable[P, dict[str, Any]]: ...

    @property
    def _parse_response(self) -> Callable[..., T_co | ErrorResponse | None]: ...


def operation_request(
    build: Callable[P, dict[str, Any]], *args: P.args, **kwargs: P.kwargs
) -> dict[str, Any]:
    """The request of an operation, with a key of its own if it takes one and none was passed."""
    request = build(*args, **kwargs)
    if "idempotency_key" in inspect.signature(build).parameters:
        request["headers"].setdefault("Idempotency-Key", request_key(None))
    return request


def protocol_of(protocol: str | None, **settings: object) -> str:
    """The protocol of an egress or resolver, which is the name of the settings that were given."""
    if protocol is not None:
        return protocol
    names = [name for name, value in settings.items() if value is not None]
    if len(names) != 1:
        raise ValueError(f"pass exactly one of {', '.join(settings)}")
    return names[0]


def with_labels(request: dict[str, Any], labels: Mapping[str, str] | None) -> dict[str, Any]:
    """Adds the filters ``label.<key>``, which the contract only describes in words."""
    for key, value in (labels or {}).items():
        request["params"][f"label.{key}"] = value
    return request
