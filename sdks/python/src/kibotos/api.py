"""The generated operations of the v1 API, for what the SDK has no method for yet.

``client.call(operation, ...)`` calls one. The operations and their arguments are those of the API,
so they change with it.
"""

from ._gen.v1.api import (
    builds,
    egresses,
    exposures,
    packs,
    registry,
    resolvers,
    templates,
    volumes,
    workspaces,
    zones,
)

__all__ = [
    "builds",
    "egresses",
    "exposures",
    "packs",
    "registry",
    "resolvers",
    "templates",
    "volumes",
    "workspaces",
    "zones",
]
