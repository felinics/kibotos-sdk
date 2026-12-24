export { Kibotos } from './client';
export type { CallOptions, KibotosClientOptions, RequestOptions } from './options';
export { DEFAULT_BASE_URL, DEFAULT_MAX_RETRIES, DEFAULT_TIMEOUT_MS, SDK_VERSION } from './http';

export {
  APIConnectionError,
  AuthenticationError,
  CapabilityUnavailableError,
  CommandError,
  ConflictError,
  KibotosAPIError,
  KibotosError,
  NotFoundError,
  PermissionDeniedError,
  RateLimitError,
  StorageFullError,
  UnexpectedStatusError,
  WaitTimeoutError,
  hasErrorCode,
  isCapabilityUnavailable,
  isCapacityUnavailable,
  isConflict,
  isInvalidState,
  isNotFound,
  isOperationInProgress,
  isPackUnavailable,
  isPermissionDenied,
  isRateLimited,
  isResourceExhausted,
  isResourceInUse,
  isRetryable,
  isStorageFull,
  isTemplateUnavailable,
  isUnauthenticated,
  isUnexpectedStatus,
  isWaitTimeout,
  resourceFromError,
} from './errors';
export type { KibotosAPIErrorInit, ResourceKind, ResourceSnapshot, WaitTimeoutErrorInit } from './errors';

export { Workspace } from './workspace';
export { Session } from './session';
export type { ConnectPortOptions } from './session';
export type { RpcClient, RpcClients } from './dataplane';
export type {
  ExposeOptions,
  SetDirectoriesOptions,
  WaitWorkspaceParams,
  WorkspaceMetricsParams,
  WorkspaceWaitOptions,
} from './workspace';
export { Process } from './process';
export type {
  AttachOptions,
  ExecOptions,
  ExecResult,
  OutputChunk,
  ProcessOptions,
  ProcessResult,
  SpawnOptions,
  TerminalSize,
  TerminationReason,
} from './process';
export { FileWatcher, WorkspaceFiles } from './files';
export type { FileStream } from './transfer';
export type {
  FileEntry,
  FileEvent,
  FileOptions,
  FileType,
  ListFilesOptions,
  MakeDirOptions,
  ReadStreamOptions,
  UploadSource,
  WriteFileOptions,
  WrittenFile,
} from './files';
export { WorkspaceDesktop } from './desktop';
export type { ClickOptions, DesktopAction, MouseButton, Position, Screenshot, ScrollOptions } from './desktop';
export { PortForward } from './port-forward';
export type { PortForwardOptions } from './port-forward';
export type { Connection } from './connection';

export { BuildsResource } from './resources/builds';
export type {
  BuildInput,
  BuildLogsParams,
  BuildOptions,
  BuildParams,
  ListBuildsParams,
  WaitBuildParams,
} from './resources/builds';
export { EgressesResource, type ListEgressesParams } from './resources/egresses';
export { ExposuresResource, type ListExposuresParams } from './resources/exposures';
export { PacksResource, type ListPacksParams, type PackWithRevision } from './resources/packs';
export { RegistryResource } from './resources/registry';
export { ResolversResource, type ListResolversParams } from './resources/resolvers';
export { TemplatesResource, type ListTemplatesParams } from './resources/templates';
export { VolumesResource, type ListVolumesParams, type WaitVolumeParams } from './resources/volumes';
export { WorkspacesResource, type ListWorkspacesParams } from './resources/workspaces';
export { ZonesResource, type ListZonesParams } from './resources/zones';
export { PageIterator } from './pagination';
export type { WaitParams } from './wait';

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
  CreateEgressRequest,
  CreateExposureRequest,
  CreatePackRequest,
  CreatePackRevisionRequest,
  CreateRegistryCredentialRequest,
  CreateResolverRequest,
  CreateTemplateRequest,
  CreateTemplateRevisionRequest,
  CreateVolumeRequest,
  CreateWorkspaceRequest,
  DirectoryUnmountedReason,
  Egress,
  EgressProtocol,
  EgressShadowsocks,
  EgressShadowsocksInput,
  EgressSocks5,
  EgressSocks5Input,
  EgressTls,
  EgressTlsInput,
  EgressWireGuard,
  EgressWireGuardInput,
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
  MultiZonePage,
  NetworkEgressRule,
  NetworkMode,
  NetworkResolverPath,
  NetworkResolverRule,
  Pack,
  PackRevision,
  PackTag,
  Page,
  PaginationParams,
  PlatformDirectories,
  RegistryCredential,
  ReplaceEgressRequest,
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
  WorkspaceData,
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
} from './types';
