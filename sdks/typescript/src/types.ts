/**
 * The types of the v1 API under the names of this SDK, listed one by one: a schema that is renamed
 * in the contract fails to compile here instead of in the code of a user.
 */
import type { CreateWorkspaceRequest as GeneratedCreateWorkspaceRequest, WorkspaceTemplateInput } from './gen/v1/types.gen';

export type {
  Build,
  BuildBaseImage,
  BuildFailure,
  BuildFailureCode,
  BuildKind,
  BuildLogs,
  BuildRegistryLoginInput,
  BuildResult,
  BuildSource,
  BuildSourceInput,
  BuildSourceType,
  BuildStatus,
  CatalogOwner,
  CreateBuildRequest,
  CreateExposureRequest,
  CreatePackRequest,
  CreatePackRevisionRequest,
  CreateRegistryCredentialRequest,
  CreateResolverRequest,
  CreateTemplateRequest,
  CreateTemplateRevisionRequest,
  CreateVolumeRequest,
  DirectoryUnmountedReason,
  Egress,
  EgressProtocol,
  EgressShadowsocks,
  EgressSocks5,
  EgressTls,
  EgressTlsInput,
  EgressWireGuard,
  ErrorResponse,
  Exposure,
  ExposureStatus,
  Failure,
  GuestAccountUnavailableReason,
  GuestCondition,
  GuestDefaultAccount,
  GuestMemoryCondition,
  GuestMemoryKill,
  GuestObservation,
  GuestProcessLimits,
  GuestTmpfsUsage,
  LatestTemplateRevision,
  NetworkEgressRule,
  NetworkMode,
  NetworkResolverPath,
  NetworkResolverRule,
  Pack,
  PackRevision,
  PackTag,
  PlatformDirectories,
  RegistryCredential,
  ReplaceResolverRequest,
  ResizeVolumeRequest,
  Resolver,
  ResolverAddress,
  ResolverHttps,
  ResolverPathType,
  ResolverProtocol,
  RevisionDeliveryState,
  RevisionSelectionState,
  ServiceTarget,
  SetPackTagRequest,
  SetTemplateTagRequest,
  ShadowsocksMethod,
  StorageObservation,
  StorageObservationTarget,
  Template,
  TemplateProcess,
  TemplateRevision,
  TemplateRevisionStatus,
  TemplateTag,
  TemplateWithRevision,
  TimeoutAction,
  UpdateEgressRequest,
  UpdateResolverRequest,
  UpdateVolumeRequest,
  StartBuildRequest,
  StartWorkspaceRequest,
  StopWorkspaceRequest,
  UpdateWorkspaceRequest,
  Volume,
  VolumeStatus,
  WorkspaceDirectory,
  WorkspaceGuestMetricsPoint,
  WorkspaceHostMetricsPoint,
  WorkspaceMetrics,
  WorkspaceNetwork,
  WorkspaceNetworkCreateInput,
  WorkspaceNetworkInput,
  WorkspacePack,
  WorkspacePackSelectorInput,
  WorkspaceResources,
  WorkspaceResourcesInput,
  WorkspaceSession,
  WorkspaceSessionScope,
  WorkspaceStatus,
  WorkspaceStop,
  WorkspaceStopCause,
  WorkspaceStopDurability,
  WorkspaceTemplate,
  WorkspaceTemplateInput,
  WorkspaceTimeout,
  WorkspaceTimeoutInput,
  WorkspaceVolume,
  WorkspaceVolumeInput,
  Zone,
  ZoneStatus,
} from './gen/v1/types.gen';

// Requests with secrets: the generator keeps the fields that are never returned in a second type.
export type {
  CreateEgressRequestWritable as CreateEgressRequest,
  EgressShadowsocksInputWritable as EgressShadowsocksInput,
  EgressSocks5InputWritable as EgressSocks5Input,
  EgressWireGuardInputWritable as EgressWireGuardInput,
  ReplaceEgressRequestWritable as ReplaceEgressRequest,
} from './gen/v1/types.gen';

/** The fields of a workspace as the API returns them. */
export type { Workspace as WorkspaceData } from './gen/v1/types.gen';

/** `template` may be the ID alone. */
export type CreateWorkspaceRequest = Omit<GeneratedCreateWorkspaceRequest, 'template'> & {
  /** The ID of a template, or an ID with a `tag` or `revision`. */
  template: string | WorkspaceTemplateInput;
};

/** One page of a list. */
export interface Page<T> {
  data: T[];
  /** Pass it as `page_token` for the next page. `null` on the last one. */
  next_page_token: string | null;
}

/** One page of a list that covers several zones. */
export interface MultiZonePage<T> extends Page<T> {
  /** Zones that did not answer. What they hold is missing from the list. */
  unavailable_zones: string[];
}

export interface PaginationParams {
  /** Items per page: default 20, at most 100. */
  limit?: number;
  /** `next_page_token` of the page before. */
  page_token?: string;
}
