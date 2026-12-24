# Written by scripts/sync.py from _async/test_parameters.py. DO NOT EDIT.
"""Sends what the other tests leave out.

The conformance server notes every query parameter and every property of a body, and
``scripts/conformance.sh`` fails when a method cannot send one that the contract has. It is enough
that a request follows the contract, so nothing here exists and most calls fail.
"""

from __future__ import annotations

import contextlib
import datetime
from collections.abc import Callable
from functools import partial
from typing import Any

from kibotos import APIError

from ..deployment import CONTROL_URL, LABELS, Deployment, skip
from .tools import new_client

NONE = "none"
RESOURCES = {"vcpus": 1, "memory_mib": 1024, "disk_mib": 20480}
VOLUME = {"id": "vol_none", "mount_path": "/data", "delete_with_workspace": True}
NETWORK: dict[str, Any] = {
    "mode": "deny_all",
    "allow": ["9.9.9.9/32"],
    "deny": ["8.8.8.8/32"],
    "egresses": [{"egress_id": "egr_none", "destinations": ["0.0.0.0/0"]}],
    "resolvers": [{"resolver_id": "rsv_none", "path": {"type": "egress", "egress_id": "egr_none"}}],
}
SELECTORS = [{"id": "x", "tag": "stable"}, {"id": "y", "revision": "r1"}]
IMAGE: dict[str, Any] = {
    "display_name": "x",
    "description": "x",
    "repository": "x",
    "digest": "sha256:" + "ab" * 32,
    "tags": ["a"],
}
ACCOUNT: dict[str, Any] = {"user": "app", "shell": "/bin/sh"}
KEY = "k" * 43 + "="
UPSTREAMS: list[dict[str, Any]] = [
    {
        "socks5": {
            "address": "proxy.example.com:1080",
            "username": "x",
            "password": "x",
            "tls": {"server_name": "proxy.example.com", "ca_cert": "x"},
        }
    },
    {
        "shadowsocks": {
            "address": "proxy.example.com:8388",
            "method": "2022-blake3-aes-128-gcm",
            "password": "x",
        }
    },
    {
        "wireguard": {
            "endpoint": "vpn.example.com:51820",
            "addresses": ["10.0.0.2"],
            "mtu": 1420,
            "peer_public_key": KEY,
            "preshared_key": KEY,
            "private_key": KEY,
        }
    },
]
SERVERS: list[dict[str, Any]] = [
    {"udp": {"address": "9.9.9.9:53"}},
    {"tcp": {"address": "9.9.9.9:53"}},
    {"tls": {"address": "9.9.9.9:53"}},
    {"https": {"url": "https://dns.example.com/dns-query"}},
]


def sent(call: Callable[[], object]) -> None:
    with contextlib.suppress(APIError):
        call()


def test_lists(shared: Deployment) -> None:
    if CONTROL_URL is None:
        skip("KIBOTOS_CONTROL_URL is not set")
    page: dict[str, Any] = {"limit": 1, "page_token": NONE}
    mine: dict[str, Any] = {**page, "zone": "x", "labels": LABELS}
    with new_client() as client:
        sent(lambda: client.workspaces.list(status="failed", guest_condition="responding", **mine))
        sent(lambda: client.volumes.list(attached=False, **mine))
        sent(lambda: client.egresses.list(**mine))
        sent(lambda: client.resolvers.list(**mine))
        sent(lambda: client.templates.list(owner="platform", zone="x", **page))
        sent(lambda: client.templates.list_revisions("tpl_none", **page))
        sent(lambda: client.packs.list(zone="x", **page))
        sent(lambda: client.builds.list(kind="pack", status="failed", zone="x", **page))
        sent(lambda: client.exposures.list("wks_none", include_revoked=True, **page))
        sent(lambda: client.zones.list(**page))


def test_workspaces_and_volumes(shared: Deployment) -> None:
    if CONTROL_URL is None:
        skip("KIBOTOS_CONTROL_URL is not set")
    timeout = {"seconds": 60, "action": "delete"}
    now = datetime.datetime.now(datetime.UTC)
    metadata: dict[str, Any] = {"name": "x", "labels": {"a": None}}
    with new_client() as client:
        for template in SELECTORS:
            sent(
                partial(
                    client.workspaces.create,
                    template,
                    name="x",
                    zone="x",
                    labels=LABELS,
                    resources=RESOURCES,
                    network=NETWORK,
                    volumes=[VOLUME],
                    packs=SELECTORS,
                    directories=["/srv"],
                    timeout=timeout,
                )
            )
        workspace = client.workspaces.ref("wks_none")
        sent(lambda: workspace.update(resources=RESOURCES, **metadata))
        sent(lambda: workspace.start(timeout=timeout))
        sent(lambda: workspace.stop(force=True))
        sent(lambda: workspace.set_timeout(60, "delete"))
        sent(lambda: workspace.set_packs(SELECTORS))
        sent(lambda: workspace.set_volumes([VOLUME]))
        sent(lambda: workspace.set_network(expected_revision=1, **NETWORK))
        sent(lambda: workspace.metrics(start=now - datetime.timedelta(minutes=1), end=now))
        sent(lambda: workspace.expose(80, ttl_seconds=60))
        sent(lambda: client.volumes.create(1, name="x", zone="x", labels=LABELS))
        sent(lambda: client.volumes.update("vol_none", **metadata))


def test_templates_packs_and_builds(shared: Deployment) -> None:
    if CONTROL_URL is None:
        skip("KIBOTOS_CONTROL_URL is not set")
    build: dict[str, Any] = {
        "display_name": "x",
        "description": "x",
        "revision_of": "tpl_none",
        "tags": ["a"],
        "zone": "x",
        "add_user": True,
    }
    archive = {
        "type": "archive",
        "containerfile": "Containerfile",
        "target": "x",
        "build_args": {"A": "b"},
        "no_cache": True,
    }
    login = {"registry": "ghcr.io", "username": "octocat", "password": "hunter22"}
    with new_client() as client:
        templates, packs, builds = client.templates, client.packs, client.builds
        sent(lambda: templates.create(zone="x", **IMAGE, **ACCOUNT))
        sent(lambda: templates.create_revision("tpl_none", **IMAGE, **ACCOUNT))
        sent(lambda: packs.create(zone="x", **IMAGE))
        sent(lambda: packs.create_revision("pck_none", **IMAGE))
        for items, id in ((templates, "tpl_none"), (packs, "pck_none")):
            sent(partial(items.set_tag, id, "a", revision="r2", expected_revision="r1"))
            sent(partial(items.set_tag, id, "a", revision="r2", expect_absent=True))
        sent(
            lambda: client.registry.create_credential("x", zone="x", lifetime_seconds=60),
        )
        sent(
            lambda: builds.create(
                "template", archive, builder_resources=RESOURCES, **ACCOUNT, **build
            )
        )
        sent(lambda: builds.create("template", {"type": "image", "image": "x"}, **build))
        sent(
            lambda: builds.start("bld_none", secrets={"token": "hunter22"}, registry_logins=[login])
        )
        sent(lambda: builds.logs("bld_none", offset=1, timeout=1))


def test_networks(shared: Deployment) -> None:
    if CONTROL_URL is None:
        skip("KIBOTOS_CONTROL_URL is not set")
    metadata: dict[str, Any] = {"name": "x", "labels": {"a": None}}
    new: dict[str, Any] = {"name": "x", "zone": "x", "labels": LABELS}
    forward: dict[str, Any] = {"udp_enabled": True, "icmp_enabled": True}
    with new_client() as client:
        egresses, resolvers = client.egresses, client.resolvers
        for upstream in UPSTREAMS:
            sent(partial(egresses.create, **upstream, **forward, **new))
            sent(partial(egresses.replace, "egr_none", **upstream, **forward))
        sent(lambda: egresses.update("egr_none", **metadata))
        for server in SERVERS:
            sent(partial(resolvers.create, **server, **new))
            sent(partial(resolvers.replace, "rsv_none", **server))
        sent(lambda: resolvers.update("rsv_none", **metadata))
