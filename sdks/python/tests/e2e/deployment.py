"""The deployment the tests run against, and what they leave there: nothing.

KIBOTOS_API_URL and KIBOTOS_API_KEY say where it is. Optional:

- KIBOTOS_CONTROL_URL: the control API of the conformance server. Without it tests that inject
  faults are skipped.
- KIBOTOS_E2E_TEMPLATE: the template of the workspaces, by default kibotos-coding. It needs python3,
  except on the conformance server.
- KIBOTOS_E2E_TEMPLATE_IMAGE: <repository>@sha256:<digest>, an image in the registry of the default
  zone to register as a template.
- KIBOTOS_E2E_PACK_IMAGE: the same for a Pack. It needs the label app.kibotos.pack.schema=v1, and
  an image with that label cannot be a template.
- KIBOTOS_E2E_PACK_SOURCE: the reference of such an image that a build can pull, from any registry.
"""

from __future__ import annotations

import functools
import inspect
import json
import os
import secrets
import sys
import time
from collections.abc import Callable, Iterator
from typing import Any, NoReturn

import httpx2
import pytest

import kibotos
from kibotos import ConflictError, Kibotos, KibotosError, NotFoundError, Workspace

from .services import missing_socket, start_services

CONTROL_URL = os.environ.get("KIBOTOS_CONTROL_URL")
TEMPLATE = os.environ.get("KIBOTOS_E2E_TEMPLATE", "kibotos-coding")


def _image(variable: str, simulated: str) -> str | None:
    """An image the deployment has. The conformance server accepts any."""
    return os.environ.get(variable) or (simulated if CONTROL_URL else None)


_PUSHED = f"prefix/app@sha256:{'ab' * 32}"
TEMPLATE_IMAGE = _image("KIBOTOS_E2E_TEMPLATE_IMAGE", _PUSHED)
PACK_IMAGE = _image("KIBOTOS_E2E_PACK_IMAGE", _PUSHED)
PACK_SOURCE = _image("KIBOTOS_E2E_PACK_SOURCE", "registry.example.com/pack:1")
# Everything the tests create has this in its name and labels.
RUN = f"sdk-py-{secrets.token_hex(4)}"
LABELS = {"kibotos-sdk-e2e": RUN}
DESCRIPTION = "Made by a test of the SDK"


def log(message: str) -> None:
    print(f"[e2e] {message}", file=sys.stderr, flush=True)


# Every public method is called, or a skipped test has said why not.

_called: set[str] = set()
_excused: dict[str, str] = {}


def _methods() -> Iterator[tuple[type, str, Any]]:
    seen: set[tuple[type, str]] = set()
    for name in kibotos.__all__:
        # Classes that do something, and not those that only hold data.
        if f"Async{name}" not in kibotos.__all__ and not name.startswith("Async"):
            continue
        # What two classes inherit is one method, of the class that defines it.
        for cls in getattr(kibotos, name).__mro__[:-1]:
            for method, value in vars(cls).items():
                if method.startswith("_") or not inspect.isfunction(value):
                    continue
                if (cls, method) not in seen:
                    seen.add((cls, method))
                    yield cls, method, value


def watch_methods() -> None:
    """Notes which methods are called from now on."""

    def recorded(name: str, function: Callable[..., Any]) -> Callable[..., Any]:
        @functools.wraps(function)
        def call(*args: Any, **kwargs: Any) -> Any:
            _called.add(name)
            return function(*args, **kwargs)

        return call

    for cls, method, function in list(_methods()):
        setattr(cls, method, recorded(f"{cls.__name__}.{method}", function))


def missed_methods() -> list[str]:
    names = {f"{cls.__name__}.{method}" for cls, method, _ in _methods()}
    return sorted(names - _called - _excused.keys())


def skip(reason: str, *methods: str) -> NoReturn:
    """Skips a test. ``methods`` are those that nothing else calls, as in ``Templates.create``."""
    for method in methods:
        _excused[method] = _excused[f"Async{method}"] = reason
    log(f"SKIPPED: {reason}" + (f" ({', '.join(methods)})" if methods else ""))
    pytest.skip(reason)


# Cleaning up


def remove(delete: Callable[[], object], *, seconds: float = 120) -> None:
    """Deletes something, and tries again while something else still uses it."""
    deadline = time.monotonic() + seconds
    pause = 0.2
    while True:
        try:
            delete()
            return
        except NotFoundError:
            return
        except ConflictError:
            if time.monotonic() > deadline:
                raise
        time.sleep(pause)
        pause = min(pause * 2, 5)


def remove_template(client: Kibotos, id: str) -> None:
    templates = client.templates
    for name, revision in templates.get(id).tags.items():
        templates.delete_tag(id, name, expected_revision=revision)
    for item in list(templates.iterate_revisions(id)):
        templates.delete_revision(id, item.id)
    templates.delete(id)


def remove_pack(client: Kibotos, id: str) -> None:
    packs = client.packs
    pack = packs.get(id)
    for name, revision in pack.tags.items():
        packs.delete_tag(id, name, expected_revision=revision)
    for item in {pack.default_revision, *pack.tags.values()} - {None}:
        packs.delete_revision(id, item)
    packs.delete(id)


def clean_up(client: Kibotos) -> list[str]:
    """Deletes everything of this run, found by its labels and names. Returns what is left."""
    left: list[str] = []

    def attempt(what: str, delete: Callable[[], object]) -> None:
        try:
            remove(delete)
        except KibotosError as error:
            left.append(f"{what}: {error}")

    def attempt_all(kind: str, find: Callable[[], Any], delete: Callable[[Any], object]) -> None:
        try:
            for item in list(find()):
                attempt(f"{kind} {item.id}", functools.partial(delete, item))
        except KibotosError as error:
            left.append(f"{kind}: {error}")

    def ours(items: Any) -> list[Any]:
        return [item for item in items if (item.display_name or "").startswith(RUN)]

    final = ("succeeded", "failed", "canceled")
    attempt_all(
        "build",
        lambda: [build for build in ours(client.builds.iterate()) if build.status not in final],
        lambda build: client.builds.cancel(build.id),
    )
    attempt_all(
        "workspace",
        lambda: [
            workspace
            for workspace in client.workspaces.iterate(labels=LABELS)
            if workspace.status not in ("deleting", "deleted")
        ],
        lambda workspace: workspace.delete(),
    )
    attempt_all(
        "volume",
        lambda: [v for v in client.volumes.iterate(labels=LABELS) if v.status != "deleting"],
        lambda volume: client.volumes.delete(volume.id),
    )
    attempt_all(
        "egress",
        lambda: client.egresses.iterate(labels=LABELS),
        lambda egress: client.egresses.delete(egress.id),
    )
    attempt_all(
        "resolver",
        lambda: client.resolvers.iterate(labels=LABELS),
        lambda resolver: client.resolvers.delete(resolver.id),
    )
    attempt_all(
        "template",
        lambda: ours(client.templates.iterate(owner="organization")),
        lambda template: remove_template(client, template.id),
    )
    attempt_all(
        "Pack",
        lambda: [pack for pack in ours(client.packs.iterate()) if pack.owner == "organization"],
        lambda pack: remove_pack(client, pack.id),
    )
    return left


# What several tests share


class Deployment:
    def __init__(self) -> None:
        self.client = Kibotos()

    @functools.cached_property
    def workspace(self) -> Workspace:
        """A workspace nobody stops or deletes."""
        workspace = self.client.workspaces.create(
            TEMPLATE,
            name=RUN,
            labels=LABELS,
            timeout={"seconds": 3600, "action": "delete"},
        )
        log(f"workspace {workspace.id}")
        return workspace

    @functools.cached_property
    def services(self) -> str:
        """The ID of the workspace, in which programs listen on ports by now. See services.py."""
        start_services(self.workspace)
        return self.workspace.id

    @functools.cached_property
    def missing_socket(self) -> str | None:
        """Why no program in the workspace ``services`` listens on a socket, if none does."""
        return missing_socket(self.client.workspaces.ref(self.services))

    @functools.cached_property
    def desktop(self) -> str:
        """The ID of a workspace with a desktop."""
        packs = [
            pack
            for pack in self.client.packs.iterate()
            if "desktop.v1" in pack.provided_capabilities
        ]
        if not packs:
            methods = [name for cls, name, _ in _methods() if cls is kibotos.Desktop]
            skip("no Pack has a desktop", *[f"Desktop.{name}" for name in methods])
        workspace = self.client.workspaces.create(
            TEMPLATE,
            name=RUN,
            labels=LABELS,
            packs=[packs[0].id],
            resources={"vcpus": 2, "memory_mib": 4096},
            timeout={"seconds": 3600, "action": "delete"},
        )
        return workspace.id


def control(method: str, path: str, body: Any = None) -> Any:
    """Calls the control API of the conformance server."""
    assert CONTROL_URL is not None
    response = httpx2.request(method, f"{CONTROL_URL}{path}", json=body, timeout=10)
    assert response.is_success, response.text
    return json.loads(response.content) if response.content else None
