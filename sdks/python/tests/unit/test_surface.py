"""What the package offers: complete, and the same with and without asyncio."""

from __future__ import annotations

import collections.abc
import enum
import inspect
import pathlib
import re
import sys
import typing
from collections.abc import Iterator
from typing import Any

import attrs
import pytest
import yaml

import kibotos
import kibotos.api
from kibotos._gen.v1 import models

ROOT = pathlib.Path(__file__).parents[4]
PAIRS = {name: name.removeprefix("Async") for name in kibotos.__all__ if name.startswith("Async")}

# Every operation of contracts/v1.yaml and the method that calls it. An operation that is missing
# here makes a test fail: give it a method, or say in LEFT_OUT why it has none.
OPERATIONS = {
    "listBuilds": "builds.list",
    "createBuild": "builds.create",
    "getBuild": "builds.get",
    "cancelBuild": "builds.cancel",
    "getBuildLogs": "builds.logs",
    "startBuild": "builds.start",
    "createBuildUpload": "builds.upload",
    "waitBuild": "builds.wait",
    "listEgresses": "egresses.list",
    "createEgress": "egresses.create",
    "deleteEgress": "egresses.delete",
    "getEgress": "egresses.get",
    "updateEgress": "egresses.update",
    "replaceEgress": "egresses.replace",
    "listPacks": "packs.list",
    "createPack": "packs.create",
    "deletePack": "packs.delete",
    "getPack": "packs.get",
    "createPackRevision": "packs.create_revision",
    "deletePackRevision": "packs.delete_revision",
    "getPackRevision": "packs.get_revision",
    "deletePackTag": "packs.delete_tag",
    "setPackTag": "packs.set_tag",
    "createRegistryCredential": "registry.create_credential",
    "listResolvers": "resolvers.list",
    "createResolver": "resolvers.create",
    "deleteResolver": "resolvers.delete",
    "getResolver": "resolvers.get",
    "updateResolver": "resolvers.update",
    "replaceResolver": "resolvers.replace",
    "listTemplates": "templates.list",
    "createTemplate": "templates.create",
    "deleteTemplate": "templates.delete",
    "getTemplate": "templates.get",
    "listTemplateRevisions": "templates.list_revisions",
    "createTemplateRevision": "templates.create_revision",
    "deleteTemplateRevision": "templates.delete_revision",
    "getTemplateRevision": "templates.get_revision",
    "deleteTemplateTag": "templates.delete_tag",
    "setTemplateTag": "templates.set_tag",
    "listVolumes": "volumes.list",
    "createVolume": "volumes.create",
    "deleteVolume": "volumes.delete",
    "getVolume": "volumes.get",
    "updateVolume": "volumes.update",
    "resizeVolume": "volumes.resize",
    "waitVolume": "volumes.wait",
    "listWorkspaces": "workspaces.list",
    "createWorkspace": "workspaces.create",
    "getWorkspace": "workspaces.get",
    "deleteWorkspace": "Workspace.delete",
    "updateWorkspace": "Workspace.update",
    "setWorkspaceDirectories": "Workspace.set_directories",
    "listExposures": "exposures.list",
    "createExposure": "Workspace.expose",
    "revokeExposure": "exposures.revoke",
    "getExposure": "exposures.get",
    "getWorkspaceMetrics": "Workspace.metrics",
    "setWorkspaceNetwork": "Workspace.set_network",
    "setWorkspacePacks": "Workspace.set_packs",
    "startWorkspace": "Workspace.start",
    "stopWorkspace": "Workspace.stop",
    "setWorkspaceTimeout": "Workspace.set_timeout",
    "setWorkspaceVolumes": "Workspace.set_volumes",
    "waitWorkspace": "Workspace.wait",
    "listZones": "zones.list",
    # Everything that happens inside a workspace gets a session when it needs one.
    "createWorkspaceSession": "Workspace.exec",
}
LEFT_OUT = {
    "getOpenAPIJSON": "the contract itself",
    "getOpenAPIYAML": "the contract itself",
    "attachWorkspaceVolume": "it detaches all other volumes; attach_volume uses setWorkspaceVolumes",
    "detachWorkspaceVolume": "it detaches all volumes; detach_volume uses setWorkspaceVolumes",
}


def test_every_operation_has_a_method() -> None:
    contract = yaml.safe_load((ROOT / "contracts/v1.yaml").read_text("utf-8"))
    operations = {
        operation["operationId"]
        for path in contract["paths"].values()
        for operation in path.values()
        if isinstance(operation, dict) and "operationId" in operation
    }
    assert operations == OPERATIONS.keys() | LEFT_OUT.keys()
    client = kibotos.Kibotos(api_key="kb_test")
    for method in OPERATIONS.values():
        owner, name = method.split(".")
        holder = getattr(kibotos, owner) if owner[0].isupper() else getattr(client, owner)
        assert callable(getattr(holder, name)), method


def test_every_operation_can_be_called_directly() -> None:
    contract = yaml.safe_load((ROOT / "contracts/v1.yaml").read_text("utf-8"))
    names = {
        re.sub(r"(?<=[a-z0-9])(?=[A-Z])", "_", operation["operationId"]).lower()
        for path in contract["paths"].values()
        for operation in path.values()
        if isinstance(operation, dict) and operation.get("tags") != ["OpenAPI"]
    }
    offered = [name for tag in kibotos.api.__all__ for name in getattr(kibotos.api, tag).__all__]
    assert sorted(offered) == sorted(names)
    for tag in kibotos.api.__all__:
        for name in getattr(kibotos.api, tag).__all__:
            operation = getattr(getattr(kibotos.api, tag), name)
            assert callable(operation._get_kwargs) and callable(operation._parse_response)


def test_a_workspace_and_its_session_have_the_same_methods() -> None:
    ours = {name for name in members(kibotos.Session) if not name.startswith("_")}
    own = {"workspace_id", "credential", "renew", "request"}
    for name in ours - own:
        assert getattr(kibotos.Session, name) is getattr(kibotos.Workspace, name)
    assert {"exec", "spawn", "attach", "forward_port", "connect", "connect_socket"} == ours - own


def test_everything_is_exported_once() -> None:
    assert len(set(kibotos.__all__)) == len(kibotos.__all__)
    for name in kibotos.__all__:
        assert hasattr(kibotos, name)


# Sync and async


def members(cls: type) -> dict[str, Any]:
    special = {"__init__", "__iter__", "__enter__", "__exit__", "__next__", "__len__", "__repr__"}
    renamed = {"__aiter__": "__iter__", "__aenter__": "__enter__", "__aexit__": "__exit__"}
    renamed["__anext__"] = "__next__"
    found = {}
    for base in reversed(cls.__mro__):
        for name, value in vars(base).items():
            name = renamed.get(name, name)
            if base is not object and (not name.startswith("_") or name in special):
                found[name] = value
    return found


def blocking(annotation: Any) -> str:
    """An annotation of asynchronous code as the blocking code should have it."""
    text = str(annotation)
    text = re.sub(r"\b(Awaitable|Coroutine\[Any, Any, )\[(.*)\]", r"\2", text)
    text = text.replace("AsyncIterator", "Iterator").replace("AsyncIterable", "Iterable")
    text = re.sub(r"\bAsync(?=[A-Z])", "", text)
    # What blocks can be returned as it is.
    return re.sub(r"Opening\[(\w+), \w+\]", r"\1", text)


@pytest.mark.parametrize(("name", "counterpart"), PAIRS.items())
def test_the_blocking_class_is_the_same(name: str, counterpart: str) -> None:
    ours, theirs = members(getattr(kibotos, name)), members(getattr(kibotos, counterpart))
    # They are attributes of instances in one class and properties in the other.
    attributes = {"local_host", "local_port"} if name == "AsyncTunnel" else set()
    assert ours.keys() == theirs.keys() - attributes
    for member, value in ours.items():
        other = theirs[member]
        if isinstance(value, property):
            value, other = value.fget, other.fget
        if not callable(value):
            continue
        assert blocking(value.__doc__ or "") == (other.__doc__ or ""), member
        if member == "__init__" and name != "AsyncKibotos":
            continue
        ours_signature, theirs_signature = inspect.signature(value), inspect.signature(other)
        assert blocking(ours_signature) == str(theirs_signature), member


# Types


def public_functions(cls: type) -> Iterator[Any]:
    for name, value in members(cls).items():
        if name.startswith("__"):
            continue
        yield value.fget if isinstance(value, property) else value


def types_in(annotation: Any) -> Iterator[type]:
    """The classes of an annotation, also those within unions, containers and callables."""
    if isinstance(annotation, list):
        for argument in annotation:
            yield from types_in(argument)
    elif arguments := typing.get_args(annotation):
        origin = typing.get_origin(annotation)
        if origin is typing.Literal:
            return
        if isinstance(origin, type):
            yield origin
        for argument in arguments:
            yield from types_in(argument)
    elif isinstance(annotation, type):
        yield annotation


def hints(value: Any) -> Iterator[Any]:
    """The annotations of a function or class, evaluated."""
    names = vars(models)

    def bare(match: re.Match[str]) -> str:
        return match[1] if match[1] in names else match[0]

    for base in reversed(value.__mro__) if isinstance(value, type) else [value]:
        module = sys.modules.get(base.__module__)
        for annotation in (
            vars(base).get("__annotations__", {}).values() if base is not object else ()
        ):
            if isinstance(annotation, typing.ForwardRef):
                annotation = annotation.__forward_arg__
            if isinstance(annotation, str):
                # The generated models quote each other, and import each other for type checkers only.
                source = re.sub(r"['\"](\w+)['\"]", bare, annotation)
                annotation = eval(source, {**names, **vars(module)})
            yield annotation


def test_every_type_of_the_public_surface_is_exported() -> None:
    exported = {id(getattr(kibotos, name)) for name in kibotos.__all__}
    waiting: list[type] = [
        value
        for name in kibotos.__all__
        if isinstance(value := getattr(kibotos, name), type) and value is not type
    ]
    seen: set[type] = set()
    missing: set[str] = set()
    while waiting:
        cls = waiting.pop()
        if cls in seen or not cls.__module__.startswith("kibotos"):
            continue
        seen.add(cls)
        if id(cls) not in exported:
            missing.add(f"{cls.__module__}.{cls.__qualname__}")
        annotations: list[Any] = []
        if attrs.has(cls) or typing.is_typeddict(cls):
            annotations += hints(cls)
        else:
            for function in public_functions(cls):
                if inspect.isfunction(function):
                    annotations += hints(function)
        for annotation in annotations:
            waiting += types_in(annotation)
    # What forward_port and connect return: something to await, or to use in a with statement.
    assert {name for name in missing if "Opening" not in name} == set()


def test_no_internals_in_the_models() -> None:
    for name in kibotos.__all__:
        value = getattr(kibotos, name)
        if isinstance(value, type) and attrs.has(value):
            assert "unset" not in str(inspect.signature(value)).lower(), name
        assert not isinstance(value, type) or not issubclass(value, enum.Enum), name
        assert value is not collections.abc.Mapping


def test_no_model_shows_a_secret() -> None:
    contract = yaml.safe_load((ROOT / "contracts/v1.yaml").read_text("utf-8"))
    secrets = [
        (schema, name)
        for schema, content in contract["components"]["schemas"].items()
        for name, value in content.get("properties", {}).items()
        if value.get("format") == "password"
    ]
    assert ("WorkspaceSession", "credential") in secrets
    for schema, name in secrets:
        assert not getattr(attrs.fields(getattr(models, schema)), name).repr, f"{schema}.{name}"
