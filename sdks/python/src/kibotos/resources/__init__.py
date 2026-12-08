"""Resource namespaces for Kibotos sync and async clients."""

from .egresses import AsyncEgressesResource, EgressesResource
from .exposures import AsyncExposuresResource, ExposuresResource
from .packs import AsyncPacksResource, PacksResource
from .registry import AsyncRegistryResource, RegistryResource
from .resolvers import AsyncResolversResource, ResolversResource
from .templates import AsyncTemplatesResource, TemplatesResource
from .volumes import AsyncVolumesResource, VolumesResource
from .workspaces import AsyncWorkspacesResource, WorkspacesResource
from .zones import AsyncZonesResource, ZonesResource

__all__ = [
    "AsyncEgressesResource",
    "AsyncExposuresResource",
    "AsyncPacksResource",
    "AsyncRegistryResource",
    "AsyncResolversResource",
    "AsyncTemplatesResource",
    "AsyncVolumesResource",
    "AsyncWorkspacesResource",
    "AsyncZonesResource",
    "EgressesResource",
    "ExposuresResource",
    "PacksResource",
    "RegistryResource",
    "ResolversResource",
    "TemplatesResource",
    "VolumesResource",
    "WorkspacesResource",
    "ZonesResource",
]
