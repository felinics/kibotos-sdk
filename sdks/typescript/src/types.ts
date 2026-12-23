/**
 * Configuration options for initializing a {@link Kibotos} client.
 */
export interface KibotosClientOptions {
  /**
   * API key (`kb_...`).
   * Defaults to `process.env.KIBOTOS_API_KEY` when running in a runtime with `process.env`.
   */
  apiKey?: string;

  /**
   * Base API URL. Trailing slashes are trimmed and `/v1` is normalized automatically.
   * Defaults to `process.env.KIBOTOS_API_URL ?? "https://api.kibo.to/v1"`.
   */
  baseUrl?: string;

  /**
   * Maximum number of retry attempts for retryable API errors and network errors.
   * Defaults to `3`. Set to `0` to disable retries.
   */
  maxRetries?: number;

  /**
   * Default per-request timeout in milliseconds.
   * Defaults to `30000` (30 seconds).
   */
  timeoutMs?: number;

  /**
   * Custom `fetch` implementation (useful for testing or custom runtimes).
   * Defaults to `globalThis.fetch`.
   */
  fetch?: typeof globalThis.fetch;

  /**
   * Additional headers merged into every request.
   */
  defaultHeaders?: Record<string, string>;
}

/**
 * Per-request options supported by all resource methods.
 */
export interface RequestOptions {
  /**
   * Explicit `Idempotency-Key` header value (1..255 characters).
   * For `POST` mutations, a UUID v4 is automatically generated and reused across retries if omitted.
   */
  idempotencyKey?: string;

  /**
   * Optional `AbortSignal` to cancel the request and any retry backoff delay.
   */
  signal?: AbortSignal;

  /**
   * Per-request timeout override in milliseconds.
   */
  timeoutMs?: number;

  /**
   * Additional per-request HTTP headers.
   */
  headers?: Record<string, string>;
}

/**
 * Standard paginated response envelope.
 */
export interface Page<T> {
  data: T[];
  next_page_token: string | null;
}

/**
 * Multi-zone paginated response envelope returned by cross-zone list endpoints.
 */
export interface MultiZonePage<T> extends Page<T> {
  unavailable_zones: string[];
}

/**
 * Common pagination query parameters.
 */
export interface PaginationParams {
  /** Maximum number of items per page (default 20, max 100). */
  limit?: number;
  /** Opaque pagination cursor returned in `next_page_token`. */
  page_token?: string;
}

/**
 * Structured failure metadata on asynchronous resources.
 */
export interface Failure {
  code: string;
  message: string;
  retryable: boolean;
}

/**
 * Structured error body inside the v1 API error envelope.
 */
export interface APIErrorBody {
  code: string;
  message: string;
  status: number;
  request_id?: string;
  retryable?: boolean;
  details?: Record<string, unknown>;
}

/**
 * Standard v1 API error envelope.
 */
export interface ErrorEnvelope {
  error: APIErrorBody;
}

// ---------------------------------------------------------------------------
// Zones
// ---------------------------------------------------------------------------

export type ZoneStatus = 'available' | 'draining';

export interface Zone {
  id: string;
  display_name: string;
  /** Optional human-readable description (up to 200 characters), or `null` when unspecified. */
  description?: string | null;
  region: string;
  /** ISO 3166-1 alpha-2 uppercase country/region code (e.g. `"JP"`, `"US"`), or `null` when unspecified. */
  country: string | null;
  status: ZoneStatus;
  default: boolean;
}

export type ListZonesParams = PaginationParams;

// ---------------------------------------------------------------------------
// Templates
// ---------------------------------------------------------------------------

export type TemplateOwner = 'platform' | 'organization';

export interface RegistryCredential {
  expires_at: string;
  password: string;
  registry: string;
  /** The granted repository, relative to `repository_prefix`. */
  repository: string;
  repository_prefix: string;
  username: string;
  zone: string;
}

export interface CreateRegistryCredentialRequest {
  /**
   * The one repository the credential can push to, below the repository prefix of the organization and without a
   * tag or digest, such as `images/runner`.
   */
  repository: string;
  /** Valid for 60–3600 seconds, default 3600. */
  lifetime_seconds?: number;
  zone?: string;
}

export interface TemplateLatestRevision {
  id: string;
  status: string;
}

export interface Template {
  zone: string | null;
  tags: Record<string, string>;
  id: string;
  owner: TemplateOwner;
  display_name: string;
  description: string | null;
  default_revision: string | null;
  latest_revision: TemplateLatestRevision | null;
  zones: string[];
  created_at: string | null;
  updated_at: string | null;
}

/** The directories an image declares for one architecture. */
export interface PlatformDirectories {
  architecture: string;
  directories: string[];
}

export interface TemplateRevision {
  /** The `VOLUME` paths of the image, by architecture. */
  platform_directories: PlatformDirectories[];
  id: string;
  template_id: string;
  status: 'building' | 'deleting' | 'disabled' | 'failed' | 'pending' | 'publishing' | 'ready';
  selection_state: 'selectable' | 'not_selectable';
  selection_reason: string | null;
  delivery_state: 'ready' | 'not_ready' | 'unknown';
  delivery_reason: string | null;
  published_at: string | null;
  failure: Failure | null;
  source: Record<string, unknown> | null;
  process: Record<string, unknown> | null;
  size_mib: number | null;
  zones: string[];
  created_at: string | null;
  ready_at: string | null;
}

export interface CreateTemplateRequest {
  description: string;
  digest: string;
  display_name: string;
  repository: string;
  shell?: string;
  tags?: string[];
  user?: string;
  zone?: string;
}

export interface CreateTemplateRevisionRequest {
  description?: string;
  digest: string;
  display_name?: string;
  repository: string;
  shell?: string;
  tags?: string[];
  user?: string;
}

export interface SetTemplateTagRequest {
  expect_absent?: boolean;
  expected_revision?: string;
  revision: string;
}

export interface TemplateTag {
  revision: string;
  tag: string;
}

export interface CreateTemplateResponse extends Template {
  revision: TemplateRevision;
}

export interface ListTemplatesParams extends PaginationParams {
  owner?: TemplateOwner;
  zone?: string;
}

export type ListTemplateRevisionsParams = PaginationParams;

// ---------------------------------------------------------------------------
// Workspaces
// ---------------------------------------------------------------------------

/**
 * Workspace lifecycle status. Maps 1:1 to native Kibotos WorkspaceState in lowercase.
 */
export type WorkspaceStatus =
  | 'creating'
  | 'available'
  | 'stopping'
  | 'stopped'
  | 'starting'
  | 'deleting'
  | 'failed'
  | 'unknown';

export type NetworkMode = 'public_internet' | 'deny_all';

export type TimeoutAction = 'stop' | 'delete';

export interface WorkspaceTemplateRef {
  id: string;
  revision: string;
}

export type WorkspaceTemplateInput = { id: string } & (
  | { tag?: string; revision?: never }
  | { revision?: string; tag?: never }
);

export type WorkspacePackSelectorInput = WorkspaceTemplateInput;

export interface WorkspaceResources {
  vcpus: number;
  memory_mib: number;
  disk_mib: number;
}

export interface WorkspaceResourcesInput {
  vcpus?: number;
  memory_mib?: number;
  disk_mib?: number;
}

export interface NetworkEgressRule {
  egress_id: string;
  destinations: string[];
}

export type NetworkResolverPath =
  | { type: 'direct' }
  | { type: 'egress'; egress_id: string };

export interface NetworkResolverRule {
  resolver_id: string;
  path: NetworkResolverPath;
}

export interface WorkspaceNetworkInput {
  mode: NetworkMode;
  allow?: string[];
  deny?: string[];
  egresses?: NetworkEgressRule[];
  resolvers?: NetworkResolverRule[];
}

export interface WorkspaceNetwork extends WorkspaceNetworkInput {
  /** Null while the workspace is stopped. */
  applied: boolean | null;
  /**
   * Changes on every policy update; pass it as `expected_revision` to update only if nobody
   * changed the policy since you read it. Absent on servers that do not report it yet.
   */
  revision?: number | null;
}

export interface WorkspaceVolumeAttachment {
  id: string;
  mount_path: string;
  delete_with_workspace: boolean;
}

export interface WorkspaceVolumeAttachmentInput {
  id: string;
  mount_path?: string;
  delete_with_workspace?: boolean;
}

export interface WorkspaceTimeout {
  expires_at: string;
  action: TimeoutAction;
}

export interface WorkspaceTimeoutInput {
  seconds: number;
  action?: TimeoutAction;
}

export interface WorkspacePack {
  tag: string | null;
  id: string;
  revision: string;
  provided_capabilities: string[];
}

export interface GuestDefaultAccount {
  available: boolean;
  name: string;
  unavailable_reason: 'not_found' | 'lookup_failed' | 'privileged' | 'no_home' | null;
}

export interface GuestMemoryKill {
  anon_bytes: number;
  command: string;
  full_stall_permille: number;
  killed_at: string;
  pid: number;
  process_count: number;
  rss_bytes: number;
  saturated_for_ms: number;
  window_ms: number;
}

export interface GuestProcessLimits {
  guest_oom_kills: number;
  managed_oom_kills: number;
  managed_task_limit_hits: number;
  session_task_limit_hits: number;
}

export interface GuestTmpfsUsage {
  path: string;
  size_bytes: number;
  used_bytes: number;
}

export interface GuestObservation {
  condition: 'responding' | 'unresponsive';
  default_account: GuestDefaultAccount | null;
  error: string | null;
  latest_memory_kill: GuestMemoryKill | null;
  memory_condition: 'normal' | 'saturated' | null;
  memory_kill_count: number;
  memory_saturated_since: string | null;
  observed_at: string;
  process_limits: GuestProcessLimits | null;
  tmpfs: GuestTmpfsUsage[];
  unresponsive_since: string | null;
}

export interface StorageObservation {
  observed_at: string;
  target: 'writable_layer' | 'volume';
  volume_id: string | null;
}

export interface WorkspaceStop {
  cause: 'requested' | 'expired' | 'host_memory_exhausted' | 'guest_shutdown' | 'guest_reset' | 'machine_exited' | 'host_isolated' | 'execution_lost';
  durability: 'confirmed' | 'unconfirmed' | null;
  message: string | null;
}

/** A directory on the writable layer as the last start left it. */
export interface WorkspaceDirectory {
  path: string;
  mounted: boolean;
  retains_data: boolean;
  /** Absent while the directory is mounted. */
  unmounted_reason?: 'removed' | 'covered' | 'not_a_directory' | 'storage_full' | 'unknown';
}

export interface Workspace {
  /** The configured directories for the next start, without those the image declares. */
  directories: string[];
  /** Changes with every update of `directories`. Pass it to `setDirectories`. */
  directories_revision: number;
  /** The actual mounts at the last start, with those the image declares and removed ones that still hold data. */
  directory_observations: WorkspaceDirectory[];
  guest_observation: GuestObservation | null;
  storage_observations: StorageObservation[];
  last_stop: WorkspaceStop | null;
  id: string;
  name: string | null;
  zone: string;
  template: WorkspaceTemplateRef;
  status: WorkspaceStatus;
  failure: Failure | null;
  resources: WorkspaceResources;
  network: WorkspaceNetwork;
  volume: WorkspaceVolumeAttachment | null;
  volumes?: WorkspaceVolumeAttachment[];
  packs?: WorkspacePack[];
  timeout: WorkspaceTimeout | null;
  labels: Record<string, string>;
  created_at: string;
  updated_at: string;
}

export interface CreateWorkspaceRequest {
  name?: string;
  zone?: string;
  template: WorkspaceTemplateInput;
  resources?: WorkspaceResourcesInput;
  network?: WorkspaceNetworkInput;
  volume?: WorkspaceVolumeAttachmentInput;
  volumes?: WorkspaceVolumeAttachmentInput[];
  packs?: Array<string | WorkspacePackSelectorInput>;
  /** Up to 16 absolute paths to add to the writable layer, none inside another. */
  directories?: string[];
  timeout?: WorkspaceTimeoutInput;
  /** Disable automatic expiration (serializes as `timeout: { seconds: 0 }`). Cannot be combined with `timeout`. */
  noTimeout?: boolean;
  labels?: Record<string, string>;
}

export interface ListWorkspacesParams extends PaginationParams {
  guest_condition?: GuestObservation['condition'];
  status?: WorkspaceStatus | WorkspaceStatus[];
  zone?: string;
  /** Label filters serialized as `label.<key>=<value>` query parameters. */
  labels?: Record<string, string>;
}

export interface UpdateWorkspaceRequest {
  name?: string | null;
  /** Set a key to `null` to delete that label. */
  labels?: Record<string, string | null>;
  resources?: WorkspaceResourcesInput;
}

export interface StartWorkspaceRequest {
  timeout?: WorkspaceTimeoutInput;
  /** Disable automatic expiration on start (serializes as `timeout: { seconds: 0 }`). Cannot be combined with `timeout`. */
  noTimeout?: boolean;
}

export interface StopWorkspaceRequest {
  force?: boolean;
}

export interface SetWorkspaceTimeoutRequest {
  seconds: number;
  action?: TimeoutAction;
}

export interface SetWorkspaceNetworkRequest extends WorkspaceNetworkInput {
  /** @deprecated Connections whose route changes are cut at once. */
  drain_seconds?: number;
  /** Integer >= 1. A mismatch fails with 409 `conflict` and nothing changes. */
  expected_revision?: number;
}

export interface SetWorkspaceVolumesRequest {
  volumes: WorkspaceVolumeAttachmentInput[];
}

export interface SetWorkspacePacksRequest {
  packs: Array<string | WorkspacePackSelectorInput>;
}

export interface SetWorkspaceDirectoriesRequest {
  /** The complete list. An empty one clears it. */
  directories: string[];
  /** The `directories_revision` of the workspace. A mismatch fails with 409 `conflict` and nothing changes. */
  expected_directories_revision: number;
}

export type WorkspaceSessionScope =
  | 'files:read'
  | 'files:write'
  | 'processes:execute'
  | 'desktop:control'
  | 'services:connect';

/** A service inside a workspace: a loopback TCP port, or a Unix socket. */
export type ServiceTarget = { tcp_family: 'ipv4' | 'ipv6'; tcp_port: number } | { unix_path: string };

export interface CreateWorkspaceSessionRequest {
  /**
   * The `generation` of the session being renewed. The request fails if the workspace has started again since.
   */
  expected_generation?: number;
  /** Up to 16 services the session may connect to. Needs `workspaces:write`. */
  service_targets?: ServiceTarget[];
}

/**
 * Gives access to the inside of one running workspace, at an address of its own. Send `credential` as a bearer
 * token, only to `endpoint`, and do not follow redirects.
 */
export interface WorkspaceSession {
  id: string;
  workspace_id: string;
  endpoint: string;
  credential: string;
  /** Which run of the workspace the session belongs to. */
  generation: number;
  /** What the session allows. It follows from the scopes of the caller. */
  scopes: WorkspaceSessionScope[];
  expires_at: string;
  /** The largest request body `endpoint` accepts. Zero means no limit. */
  max_request_body_bytes: number;
}

export interface WorkspaceMetricsParams {
  start?: string | Date;
  end?: string | Date;
}

export interface WorkspaceGuestMetricsPoint {
  time: string;
  cpu_count: number;
  cpu_used_percent: number;
  disk_total_bytes: number;
  disk_used_bytes: number;
  memory_cache_bytes: number;
  memory_total_bytes: number;
  memory_used_bytes: number;
}

export interface WorkspaceHostMetricsPoint {
  time: string;
  cpu_cores?: number;
  cpu_pressure_some_ratio?: number;
  io_pressure_full_ratio?: number;
  io_pressure_some_ratio?: number;
  memory_bytes?: number;
  memory_pressure_full_ratio?: number;
  memory_pressure_some_ratio?: number;
  network_receive_bytes_per_second?: number;
  network_receive_dropped_per_second?: number;
  network_receive_packets_per_second?: number;
  network_transmit_bytes_per_second?: number;
  network_transmit_dropped_per_second?: number;
  network_transmit_packets_per_second?: number;
}

export interface WorkspaceMetrics {
  earliest_time: string | null;
  guest: WorkspaceGuestMetricsPoint[];
  host: WorkspaceHostMetricsPoint[];
  step_seconds: number;
}

export interface AttachVolumeRequest {
  id: string;
  mount_path?: string;
  delete_with_workspace?: boolean;
}

export interface WaitWorkspaceParams {
  /** One or more target statuses to wait for. */
  status: WorkspaceStatus | WorkspaceStatus[];
  /**
   * Total wait timeout in seconds. Defaults to `30`.
   * Values greater than `60` automatically loop across `<= 60s` server wait calls.
   */
  timeoutSeconds?: number;
}

// ---------------------------------------------------------------------------
// Exposures
// ---------------------------------------------------------------------------

export type ExposureStatus = 'active' | 'revoked';

export interface Exposure {
  id: string;
  workspace_id: string;
  port: number;
  url: string;
  status: ExposureStatus;
  expires_at: string;
  revoked_at: string | null;
  created_at: string;
}

export interface CreateExposureRequest {
  port: number;
  ttl_seconds?: number;
}

export interface ListExposuresParams extends PaginationParams {
  include_revoked?: boolean;
}

// ---------------------------------------------------------------------------
// Volumes
// ---------------------------------------------------------------------------

/**
 * Volume lifecycle status. Maps 1:1 to native Kibotos VolumeState in lowercase:
 * `workspace_id` expresses workspace binding; `available` means ready and not
 * mounted to a running workspace; `attached` means mounted to a running workspace;
 * `lost` means the underlying storage pool was lost.
 */
export type VolumeStatus =
  | 'creating'
  | 'available'
  | 'attached'
  | 'resizing'
  | 'deleting'
  | 'failed'
  | 'lost'
  | 'unknown';

export interface Volume {
  id: string;
  name: string | null;
  zone: string;
  size_gib: number;
  status: VolumeStatus;
  failure: Failure | null;
  workspace_id: string | null;
  labels: Record<string, string>;
  created_at: string;
  updated_at: string;
}

export interface CreateVolumeRequest {
  name?: string;
  zone?: string;
  size_gib: number;
  labels?: Record<string, string>;
}

export interface ListVolumesParams extends PaginationParams {
  zone?: string;
  attached?: boolean;
  /** Label filters serialized as `label.<key>=<value>` query parameters. */
  labels?: Record<string, string>;
}

export interface UpdateVolumeRequest {
  name?: string | null;
  /** Set a key to `null` to delete that label. */
  labels?: Record<string, string | null>;
}

export interface ResizeVolumeRequest {
  size_gib: number;
}

export interface WaitVolumeParams {
  /** One or more target statuses to wait for. */
  status: VolumeStatus | VolumeStatus[];
  /**
   * Total wait timeout in seconds. Defaults to `30`.
   * Values greater than `60` automatically loop across `<= 60s` server wait calls.
   */
  timeoutSeconds?: number;
}

// Packs and network resources

interface PackRelease {
  id: string;
  architecture: string;
  architectures: string[];
  guest_requirements: string[];
  provided_capabilities: string[];
  published_at: string;
  version: string;
  zones: string[];
}

export type PackOwner = 'platform' | 'organization';

export interface Pack extends PackRelease {
  owner: PackOwner;
  tags: Record<string, string>;
  default_revision: string;
  description: string;
  display_name: string;
}

export interface PackRevision extends PackRelease {
  selection_state: string;
  selection_reason: string | null;
  delivery_state: string;
  delivery_reason: string | null;
  pack_id: string;
}

/** Publishes an image of the managed registry as an organization Pack. */
export interface CreatePackRequest {
  description: string;
  digest: string;
  display_name: string;
  repository: string;
  tags?: string[];
  zone?: string;
}

export interface CreatePackRevisionRequest {
  description?: string;
  digest: string;
  display_name?: string;
  repository: string;
  tags?: string[];
}

/** Pass `expected_revision` to move a tag, or `expect_absent` for a new one. */
export interface SetPackTagRequest {
  expect_absent?: boolean;
  expected_revision?: string;
  revision: string;
}

export interface PackTag {
  revision: string;
  tag: string;
}

export interface ListPacksParams extends PaginationParams {
  zone?: string;
}

export interface ListEgressesParams extends ListPacksParams {
  labels?: Record<string, string>;
}

export type ListResolversParams = ListEgressesParams;

export interface EgressTLS {
  ca_cert?: string | null;
  server_name?: string | null;
}

export interface EgressSocks5 {
  address: string;
  tls?: EgressTLS | null;
  username?: string | null;
}

export interface EgressSocks5Input extends EgressSocks5 {
  /** Write-only. Supply again when replacing the configuration. */
  password?: string | null;
}

export interface EgressWireGuard {
  addresses: string[];
  endpoint: string;
  mtu: number;
  peer_public_key: string;
  public_key: string;
}

export interface EgressWireGuardInput {
  addresses: string[];
  endpoint: string;
  mtu?: number;
  peer_public_key: string;
  preshared_key?: string | null;
  private_key: string;
}

export interface EgressShadowsocks {
  address: string;
  method: '2022-blake3-aes-128-gcm' | '2022-blake3-aes-256-gcm' | '2022-blake3-chacha20-poly1305';
}

export interface EgressShadowsocksInput extends EgressShadowsocks {
  password: string;
}

interface ZonedNetworkResource {
  id: string;
  name: string | null;
  zone: string;
  labels: Record<string, string>;
  revision: number;
  created_at: string;
  updated_at: string;
}

interface CreateNetworkResourceRequest {
  name?: string;
  zone?: string;
  labels?: Record<string, string>;
}

type EgressConfig<Socks5, WireGuard, Shadowsocks> =
  | { protocol: 'socks5'; socks5: Socks5 }
  | { protocol: 'wireguard'; wireguard: WireGuard }
  | { protocol: 'shadowsocks'; shadowsocks: Shadowsocks };

export type Egress = ZonedNetworkResource & EgressConfig<EgressSocks5, EgressWireGuard, EgressShadowsocks> & {
  /** Forward UDP to policy destinations. SOCKS5 uses an unencrypted UDP relay. */
  udp_enabled: boolean;
  icmp_enabled: boolean;
};

type EgressInput = EgressConfig<EgressSocks5Input, EgressWireGuardInput, EgressShadowsocksInput> & {
  /** Forward UDP to policy destinations, including DNS. */
  udp_enabled?: boolean;
  icmp_enabled?: boolean;
};

export type CreateEgressRequest = CreateNetworkResourceRequest & EgressInput;

export type ReplaceEgressRequest = EgressInput & {
  /** @deprecated Existing connections are cut when the new settings take effect. WireGuard accepts only zero. */
  drain_seconds?: number;
};

export interface UpdateEgressRequest {
  name?: string | null;
  labels?: Record<string, string | null>;
}

export interface ResolverAddress {
  address: string;
}

export interface ResolverHTTPS {
  url: string;
}

interface ResolverConfig {
  protocol: 'udp' | 'tcp' | 'tls' | 'https';
  udp?: ResolverAddress;
  tcp?: ResolverAddress;
  tls?: ResolverAddress;
  https?: ResolverHTTPS;
}

export interface Resolver extends ZonedNetworkResource, ResolverConfig {}

export interface CreateResolverRequest extends CreateNetworkResourceRequest, ResolverConfig {}

export type ReplaceResolverRequest = ResolverConfig;
export type UpdateResolverRequest = UpdateEgressRequest;

// Workspace data plane

export interface ExecRequest {
  argv: string[];
  env?: Record<string, string>;
  max_output_bytes?: number;
  stdin?: string | null;
  timeout_seconds?: number;
  user?: string | null;
  working_dir?: string | null;
}

export interface ExecResponse {
  duration_ms: number;
  exit_code: number | null;
  signal: number | null;
  stdout: string;
  stderr: string;
  termination_reason:
    | 'exited'
    | 'signaled'
    | 'timed_out'
    | 'canceled'
    | 'failed'
    | 'memory_saturated'
    | 'out_of_memory';
  truncated: boolean;
}

export interface ExecEvent {
  event: 'started' | 'stdout' | 'stderr' | 'heartbeat' | 'exited' | 'error';
  /** The decoded JSON payload, or the original text when the payload is not JSON. */
  data: unknown;
}

export interface FileEntry {
  path: string;
  name: string;
  type: string;
  mode: string;
  modified_at: string | null;
  size_bytes: number;
}

export interface FileList {
  path: string;
  entries: FileEntry[];
}

export interface FileWriteResult {
  path: string;
  size_bytes: number;
  sha256: string;
}

export interface FileOptions extends RequestOptions {
  user?: string;
}

export interface ListFilesOptions extends FileOptions {
  depth?: number;
}

export interface ReadFileOptions extends FileOptions {
  range?: string;
  ifNoneMatch?: string;
  as?: 'response' | 'bytes' | 'stream';
}

export interface WriteFileOptions extends FileOptions {
  mode?: string;
  createOnly?: boolean;
}

export type FileContent = Uint8Array | ReadableStream<Uint8Array> | string | Blob;

export interface MakeDirectoryRequest {
  path: string;
  mode?: string;
  user?: string | null;
}

export interface MoveFileRequest {
  source: string;
  destination: string;
  user?: string | null;
}
