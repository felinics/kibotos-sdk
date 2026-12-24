"""The official Python SDK for Kibotos.

``Kibotos`` is the client, and ``AsyncKibotos`` the same for asyncio. The modules ``kibotos.api``,
``kibotos.models`` and ``kibotos.rpc`` hold the generated layer below, for what has no method yet.
"""

from ._async.client import AsyncKibotos
from ._async.desktop import AsyncDesktop
from ._async.files import AsyncFileReader, AsyncFiles, AsyncFileWatch
from ._async.pages import AsyncItems
from ._async.process import AsyncProcess
from ._async.resources.builds import AsyncBuilds
from ._async.resources.egresses import AsyncEgresses
from ._async.resources.exposures import AsyncExposures
from ._async.resources.packs import AsyncPacks
from ._async.resources.registry import AsyncRegistry
from ._async.resources.resolvers import AsyncResolvers
from ._async.resources.templates import AsyncTemplates
from ._async.resources.volumes import AsyncVolumes
from ._async.resources.workspaces import AsyncWorkspaces
from ._async.resources.zones import AsyncZones
from ._async.session import AsyncSession
from ._async.workspace import AsyncWorkspace
from ._convert import OMIT
from ._desktop import (
    ClickAction,
    DesktopAction,
    KeyName,
    MouseButton,
    MouseButtonAction,
    MoveAction,
    PressAction,
    Screenshot,
    ScrollAction,
    ScrollDirection,
    TextAction,
    WaitAction,
)
from ._files import EntryType, FileEntry, FileEvent, FileEventType, FileWriteResult
from ._gen.v1.models.build import Build
from ._gen.v1.models.build_base_image import BuildBaseImage
from ._gen.v1.models.build_failure import BuildFailure
from ._gen.v1.models.build_failure_code import BuildFailureCode
from ._gen.v1.models.build_kind import BuildKind
from ._gen.v1.models.build_logs import BuildLogs
from ._gen.v1.models.build_registry_login_input import BuildRegistryLoginInput
from ._gen.v1.models.build_result import BuildResult
from ._gen.v1.models.build_source import BuildSource
from ._gen.v1.models.build_source_build_args import BuildSourceBuildArgs
from ._gen.v1.models.build_source_build_args_input import BuildSourceBuildArgsInput
from ._gen.v1.models.build_source_input import BuildSourceInput
from ._gen.v1.models.build_source_type import BuildSourceType
from ._gen.v1.models.build_status import BuildStatus
from ._gen.v1.models.catalog_owner import CatalogOwner
from ._gen.v1.models.directory_unmounted_reason import DirectoryUnmountedReason
from ._gen.v1.models.egress import Egress
from ._gen.v1.models.egress_labels import EgressLabels
from ._gen.v1.models.egress_protocol import EgressProtocol
from ._gen.v1.models.egress_shadowsocks import EgressShadowsocks
from ._gen.v1.models.egress_shadowsocks_input import EgressShadowsocksInput
from ._gen.v1.models.egress_socks_5 import EgressSocks5
from ._gen.v1.models.egress_socks_5_input import EgressSocks5Input
from ._gen.v1.models.egress_tls import EgressTLS
from ._gen.v1.models.egress_tls_input import EgressTLSInput
from ._gen.v1.models.egress_wire_guard import EgressWireGuard
from ._gen.v1.models.egress_wire_guard_input import EgressWireGuardInput
from ._gen.v1.models.exposure import Exposure
from ._gen.v1.models.exposure_status import ExposureStatus
from ._gen.v1.models.failure import Failure
from ._gen.v1.models.guest_account_unavailable_reason import GuestAccountUnavailableReason
from ._gen.v1.models.guest_condition import GuestCondition
from ._gen.v1.models.guest_default_account import GuestDefaultAccount
from ._gen.v1.models.guest_memory_condition import GuestMemoryCondition
from ._gen.v1.models.guest_memory_kill import GuestMemoryKill
from ._gen.v1.models.guest_observation import GuestObservation
from ._gen.v1.models.guest_process_limits import GuestProcessLimits
from ._gen.v1.models.guest_tmpfs_usage import GuestTmpfsUsage
from ._gen.v1.models.latest_template_revision import LatestTemplateRevision
from ._gen.v1.models.network_egress_rule import NetworkEgressRule
from ._gen.v1.models.network_mode import NetworkMode
from ._gen.v1.models.network_resolver_path import NetworkResolverPath
from ._gen.v1.models.network_resolver_rule import NetworkResolverRule
from ._gen.v1.models.pack import Pack
from ._gen.v1.models.pack_revision import PackRevision
from ._gen.v1.models.pack_tag import PackTag
from ._gen.v1.models.pack_tags import PackTags
from ._gen.v1.models.platform_directories import PlatformDirectories
from ._gen.v1.models.registry_credential import RegistryCredential
from ._gen.v1.models.resolver import Resolver
from ._gen.v1.models.resolver_address import ResolverAddress
from ._gen.v1.models.resolver_https import ResolverHTTPS
from ._gen.v1.models.resolver_labels import ResolverLabels
from ._gen.v1.models.resolver_path_type import ResolverPathType
from ._gen.v1.models.resolver_protocol import ResolverProtocol
from ._gen.v1.models.revision_delivery_state import RevisionDeliveryState
from ._gen.v1.models.revision_selection_state import RevisionSelectionState
from ._gen.v1.models.service_target import ServiceTarget
from ._gen.v1.models.shadowsocks_method import ShadowsocksMethod
from ._gen.v1.models.storage_observation import StorageObservation
from ._gen.v1.models.storage_observation_target import StorageObservationTarget
from ._gen.v1.models.template import Template
from ._gen.v1.models.template_process import TemplateProcess
from ._gen.v1.models.template_process_env import TemplateProcessEnv
from ._gen.v1.models.template_revision import TemplateRevision
from ._gen.v1.models.template_revision_source import TemplateRevisionSource
from ._gen.v1.models.template_revision_status import TemplateRevisionStatus
from ._gen.v1.models.template_tag import TemplateTag
from ._gen.v1.models.template_tags import TemplateTags
from ._gen.v1.models.template_with_revision import TemplateWithRevision
from ._gen.v1.models.template_with_revision_tags import TemplateWithRevisionTags
from ._gen.v1.models.timeout_action import TimeoutAction
from ._gen.v1.models.volume import Volume
from ._gen.v1.models.volume_labels import VolumeLabels
from ._gen.v1.models.volume_status import VolumeStatus
from ._gen.v1.models.workspace import Workspace as WorkspaceData
from ._gen.v1.models.workspace_directory import WorkspaceDirectory
from ._gen.v1.models.workspace_guest_metrics_point import WorkspaceGuestMetricsPoint
from ._gen.v1.models.workspace_host_metrics_point import WorkspaceHostMetricsPoint
from ._gen.v1.models.workspace_labels import WorkspaceLabels
from ._gen.v1.models.workspace_metrics import WorkspaceMetrics
from ._gen.v1.models.workspace_network import WorkspaceNetwork
from ._gen.v1.models.workspace_network_create_input import WorkspaceNetworkCreateInput
from ._gen.v1.models.workspace_pack import WorkspacePack
from ._gen.v1.models.workspace_pack_selector_input import WorkspacePackSelectorInput
from ._gen.v1.models.workspace_resources import WorkspaceResources
from ._gen.v1.models.workspace_resources_input import WorkspaceResourcesInput
from ._gen.v1.models.workspace_session import WorkspaceSession
from ._gen.v1.models.workspace_session_scope import WorkspaceSessionScope
from ._gen.v1.models.workspace_status import WorkspaceStatus
from ._gen.v1.models.workspace_stop import WorkspaceStop
from ._gen.v1.models.workspace_stop_cause import WorkspaceStopCause
from ._gen.v1.models.workspace_stop_durability import WorkspaceStopDurability
from ._gen.v1.models.workspace_template import WorkspaceTemplate
from ._gen.v1.models.workspace_template_input import WorkspaceTemplateInput
from ._gen.v1.models.workspace_timeout import WorkspaceTimeout
from ._gen.v1.models.workspace_timeout_input import WorkspaceTimeoutInput
from ._gen.v1.models.workspace_volume import WorkspaceVolume
from ._gen.v1.models.workspace_volume_input import WorkspaceVolumeInput
from ._gen.v1.models.zone import Zone
from ._gen.v1.models.zone_status import ZoneStatus
from ._pages import Page
from ._process import OutputChunk, OutputStream, ProcessResult, PtySize, TerminationReason
from ._service import AsyncConnection, AsyncTunnel
from ._sync.client import Kibotos
from ._sync.desktop import Desktop
from ._sync.files import FileReader, Files, FileWatch
from ._sync.pages import Items
from ._sync.process import Process
from ._sync.resources.builds import Builds
from ._sync.resources.egresses import Egresses
from ._sync.resources.exposures import Exposures
from ._sync.resources.packs import Packs
from ._sync.resources.registry import Registry
from ._sync.resources.resolvers import Resolvers
from ._sync.resources.templates import Templates
from ._sync.resources.volumes import Volumes
from ._sync.resources.workspaces import Workspaces
from ._sync.resources.zones import Zones
from ._sync.service import Connection, Tunnel
from ._sync.session import Session
from ._sync.workspace import Workspace
from ._version import __version__
from ._workspace import PackInput, TemplateInput, TimeoutInput, VolumeInput
from .errors import (
    APIConnectionError,
    APIError,
    AuthenticationError,
    CapabilityUnavailableError,
    CommandError,
    ConflictError,
    KibotosError,
    NotFoundError,
    PermissionDeniedError,
    RateLimitError,
    ResourceFailure,
    ResourceSnapshot,
    StorageFullError,
    UnexpectedStatusError,
    WaitTimeoutError,
    has_error_code,
    is_capability_unavailable,
    is_capacity_unavailable,
    is_conflict,
    is_invalid_state,
    is_not_found,
    is_operation_in_progress,
    is_pack_unavailable,
    is_permission_denied,
    is_rate_limited,
    is_resource_exhausted,
    is_resource_in_use,
    is_retryable,
    is_storage_full,
    is_template_unavailable,
    is_unauthenticated,
    is_unexpected_status,
    is_wait_timeout,
    resource_from_error,
)

__all__ = [
    "__version__",
    # Client
    "AsyncKibotos",
    "Kibotos",
    # Workspace
    "AsyncWorkspace",
    "AsyncSession",
    "AsyncProcess",
    "AsyncFiles",
    "AsyncFileReader",
    "AsyncFileWatch",
    "AsyncDesktop",
    "AsyncConnection",
    "AsyncTunnel",
    "Workspace",
    "Session",
    "WorkspaceSession",
    "WorkspaceSessionScope",
    "ServiceTarget",
    "Process",
    "Files",
    "FileReader",
    "FileWatch",
    "Desktop",
    "Connection",
    "Tunnel",
    # Resources
    "AsyncBuilds",
    "AsyncEgresses",
    "AsyncExposures",
    "AsyncPacks",
    "AsyncRegistry",
    "AsyncResolvers",
    "AsyncTemplates",
    "AsyncVolumes",
    "AsyncWorkspaces",
    "AsyncZones",
    "Builds",
    "Egresses",
    "Exposures",
    "Packs",
    "Registry",
    "Resolvers",
    "Templates",
    "Volumes",
    "Workspaces",
    "Zones",
    # Processes
    "OutputChunk",
    "OutputStream",
    "ProcessResult",
    "PtySize",
    "TerminationReason",
    # Files
    "EntryType",
    "FileEntry",
    "FileEvent",
    "FileEventType",
    "FileWriteResult",
    # Desktop
    "ClickAction",
    "DesktopAction",
    "KeyName",
    "MouseButton",
    "MouseButtonAction",
    "MoveAction",
    "PressAction",
    "Screenshot",
    "ScrollAction",
    "ScrollDirection",
    "TextAction",
    "WaitAction",
    # Lists and arguments
    "Page",
    "AsyncItems",
    "Items",
    "OMIT",
    "PackInput",
    "TemplateInput",
    "TimeoutInput",
    "VolumeInput",
    # Errors
    "APIConnectionError",
    "APIError",
    "AuthenticationError",
    "CapabilityUnavailableError",
    "CommandError",
    "ConflictError",
    "KibotosError",
    "NotFoundError",
    "PermissionDeniedError",
    "RateLimitError",
    "ResourceFailure",
    "ResourceSnapshot",
    "StorageFullError",
    "UnexpectedStatusError",
    "WaitTimeoutError",
    "has_error_code",
    "is_capability_unavailable",
    "is_capacity_unavailable",
    "is_conflict",
    "is_invalid_state",
    "is_not_found",
    "is_operation_in_progress",
    "is_pack_unavailable",
    "is_permission_denied",
    "is_rate_limited",
    "is_resource_exhausted",
    "is_resource_in_use",
    "is_retryable",
    "is_storage_full",
    "is_template_unavailable",
    "is_unauthenticated",
    "is_unexpected_status",
    "is_wait_timeout",
    "resource_from_error",
    # Workspaces
    "DirectoryUnmountedReason",
    "Failure",
    "GuestAccountUnavailableReason",
    "GuestCondition",
    "GuestDefaultAccount",
    "GuestMemoryCondition",
    "GuestMemoryKill",
    "GuestObservation",
    "GuestProcessLimits",
    "GuestTmpfsUsage",
    "NetworkEgressRule",
    "NetworkMode",
    "NetworkResolverPath",
    "NetworkResolverRule",
    "PlatformDirectories",
    "ResolverPathType",
    "StorageObservation",
    "StorageObservationTarget",
    "TimeoutAction",
    "WorkspaceDirectory",
    "WorkspaceGuestMetricsPoint",
    "WorkspaceHostMetricsPoint",
    "WorkspaceLabels",
    "WorkspaceMetrics",
    "WorkspaceNetwork",
    "WorkspaceNetworkCreateInput",
    "WorkspacePack",
    "WorkspacePackSelectorInput",
    "WorkspaceResources",
    "WorkspaceResourcesInput",
    "WorkspaceStatus",
    "WorkspaceStop",
    "WorkspaceStopCause",
    "WorkspaceStopDurability",
    "WorkspaceTemplate",
    "WorkspaceTemplateInput",
    "WorkspaceTimeout",
    "WorkspaceTimeoutInput",
    "WorkspaceVolume",
    "WorkspaceVolumeInput",
    "WorkspaceData",
    # Volumes, exposures and zones
    "Exposure",
    "ExposureStatus",
    "Volume",
    "VolumeLabels",
    "VolumeStatus",
    "Zone",
    "ZoneStatus",
    # Egresses and resolvers
    "Egress",
    "EgressLabels",
    "EgressProtocol",
    "EgressShadowsocks",
    "EgressShadowsocksInput",
    "EgressSocks5",
    "EgressSocks5Input",
    "EgressTLS",
    "EgressTLSInput",
    "EgressWireGuard",
    "EgressWireGuardInput",
    "Resolver",
    "ResolverAddress",
    "ResolverHTTPS",
    "ResolverLabels",
    "ResolverProtocol",
    "ShadowsocksMethod",
    # Templates, Packs and builds
    "Build",
    "BuildBaseImage",
    "BuildFailure",
    "BuildFailureCode",
    "BuildKind",
    "BuildLogs",
    "BuildRegistryLoginInput",
    "BuildResult",
    "BuildSource",
    "BuildSourceBuildArgs",
    "BuildSourceBuildArgsInput",
    "BuildSourceInput",
    "BuildSourceType",
    "BuildStatus",
    "CatalogOwner",
    "LatestTemplateRevision",
    "Pack",
    "PackRevision",
    "PackTag",
    "PackTags",
    "RegistryCredential",
    "RevisionDeliveryState",
    "RevisionSelectionState",
    "Template",
    "TemplateProcess",
    "TemplateProcessEnv",
    "TemplateRevision",
    "TemplateRevisionSource",
    "TemplateRevisionStatus",
    "TemplateTag",
    "TemplateTags",
    "TemplateWithRevision",
    "TemplateWithRevisionTags",
]
