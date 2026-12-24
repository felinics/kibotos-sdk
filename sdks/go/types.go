package kibotos

import (
	"encoding/json"
	"errors"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// Ptr returns a pointer to v.
func Ptr[T any](v T) *T { return &v }

// Nullable is a field of an update that can be left alone (the zero value),
// set with [Some] or removed with [Null].
type Nullable[T any] struct {
	// Set reports whether the update changes the field.
	Set bool
	// Valid reports whether the field gets a value; otherwise it is removed.
	Valid bool
	// Value is the new value.
	Value T
}

// Some sets a field to v.
func Some[T any](v T) Nullable[T] { return Nullable[T]{Set: true, Valid: true, Value: v} }

// Null removes the value of a field.
func Null[T any]() Nullable[T] { return Nullable[T]{Set: true} }

// MarshalJSON implements [json.Marshaler].
func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(n.Value)
}

// Failure tells why an operation on a workspace or volume failed.
type Failure = v1.Failure

// Workspaces.
type (
	// WorkspaceData is what the API says about a workspace. A [Workspace]
	// embeds it.
	WorkspaceData = v1.Workspace
	// WorkspaceStatus is the status of a workspace.
	WorkspaceStatus = v1.WorkspaceStatus
	// WorkspaceTemplate is the template revision a workspace runs from.
	WorkspaceTemplate = v1.WorkspaceTemplate
	// WorkspaceResources are the compute resources of a workspace.
	WorkspaceResources = v1.WorkspaceResources
	// WorkspaceTimeout tells when a workspace expires.
	WorkspaceTimeout = v1.WorkspaceTimeout
	// WorkspaceVolume is a volume bound to a workspace.
	WorkspaceVolume = v1.WorkspaceVolume
	// WorkspacePack is a Pack bound to a workspace.
	WorkspacePack = v1.WorkspacePack
	// WorkspaceNetwork is the outbound network policy of a workspace.
	WorkspaceNetwork = v1.WorkspaceNetwork
	// WorkspaceDirectory tells what the latest start did with a directory.
	WorkspaceDirectory = v1.WorkspaceDirectory
	// DirectoryUnmountedReason tells why a directory is not mounted.
	DirectoryUnmountedReason = v1.DirectoryUnmountedReason
	// WorkspaceStop describes the latest stop of a workspace.
	WorkspaceStop = v1.WorkspaceStop
	// WorkspaceStopCause tells why a workspace stopped.
	WorkspaceStopCause = v1.WorkspaceStopCause
	// WorkspaceStopDurability tells whether all writes reached the disks
	// before a workspace stopped.
	WorkspaceStopDurability = v1.WorkspaceStopDurability
	// StorageObservation is a disk that failed a read or write.
	StorageObservation = v1.StorageObservation
	// StorageObservationTarget names a disk of a workspace.
	StorageObservationTarget = v1.StorageObservationTarget
	// GuestObservation is a health report from inside a workspace.
	GuestObservation = v1.GuestObservation
	// GuestCondition tells whether a workspace responds.
	GuestCondition = v1.GuestCondition
	// GuestMemoryCondition tells whether a workspace is short of memory.
	GuestMemoryCondition = v1.GuestMemoryCondition
	// GuestMemoryKill is a process that ended because memory ran out.
	GuestMemoryKill = v1.GuestMemoryKill
	// GuestProcessLimits are the limits of processes in a workspace.
	GuestProcessLimits = v1.GuestProcessLimits
	// GuestTmpfsUsage is how full a file system in memory is.
	GuestTmpfsUsage = v1.GuestTmpfsUsage
	// GuestDefaultAccount is the account processes run as by default.
	GuestDefaultAccount = v1.GuestDefaultAccount
	// GuestAccountUnavailableReason tells why there is no default account.
	GuestAccountUnavailableReason = v1.GuestAccountUnavailableReason
	// WorkspaceMetrics is the resource usage of a workspace over time.
	WorkspaceMetrics = v1.WorkspaceMetrics
	// WorkspaceHostMetricsPoint is usage measured outside the workspace.
	WorkspaceHostMetricsPoint = v1.WorkspaceHostMetricsPoint
	// WorkspaceGuestMetricsPoint is usage measured inside the workspace.
	WorkspaceGuestMetricsPoint = v1.WorkspaceGuestMetricsPoint

	// CreateWorkspaceRequest describes a new workspace. Only Template is
	// required.
	CreateWorkspaceRequest = v1.CreateWorkspaceRequest
	// TemplateRef selects a template and optionally one of its tags or
	// revisions. The default is the tag "latest".
	TemplateRef = v1.WorkspaceTemplateInput
	// Resources are the compute resources of a workspace. A field that is
	// zero gets the default, or keeps its value in an update.
	Resources = v1.WorkspaceResourcesInput
	// Timeout tells when a workspace expires, counted from now. Set Seconds
	// to [NoTimeout] for a workspace that never expires.
	Timeout = v1.WorkspaceTimeoutInput
	// TimeoutAction is what happens to a workspace that expires.
	TimeoutAction = v1.TimeoutAction
	// VolumeMount binds a volume to a workspace.
	VolumeMount = v1.WorkspaceVolumeInput
	// PackRef selects a Pack and optionally one of its tags or revisions. The
	// default is the tag "latest".
	PackRef = v1.WorkspacePackSelectorInput
	// NetworkPolicy is the outbound network policy of a new workspace.
	NetworkPolicy = v1.WorkspaceNetworkCreateInput
	// SetNetworkRequest is the complete policy [Workspace.SetNetwork] sets.
	SetNetworkRequest = v1.WorkspaceNetworkInput
	// NetworkMode is the basic rule of a network policy.
	NetworkMode = v1.NetworkMode
	// NetworkEgressRule sends destinations through an egress.
	NetworkEgressRule = v1.NetworkEgressRule
	// NetworkResolverRule sends DNS queries to a resolver.
	NetworkResolverRule = v1.NetworkResolverRule
	// NetworkResolverPath tells how DNS queries reach a resolver.
	NetworkResolverPath = v1.NetworkResolverPath
	// ResolverPathType is direct or through an egress.
	ResolverPathType = v1.ResolverPathType
)

// NoTimeout as the Seconds of a [Timeout] turns the expiration off. A zero
// there is an error, because it looks like a forgotten value.
const NoTimeout = -1

// timeoutInput checks a timeout and brings it into the form of the API, where
// zero seconds mean no expiration.
func timeoutInput(t Timeout) (Timeout, error) {
	switch {
	case t.Seconds == NoTimeout:
		return Timeout{}, nil
	case t.Seconds <= 0:
		return t, errors.New("kibotos: Timeout.Seconds must be positive; use NoTimeout to turn the expiration off")
	}
	return t, nil
}

// What happens to a workspace that expires.
const (
	TimeoutActionStop   = v1.TimeoutActionStop
	TimeoutActionDelete = v1.TimeoutActionDelete
)

// The statuses of a workspace.
const (
	WorkspaceStatusCreating  = v1.WorkspaceStatusCreating
	WorkspaceStatusAvailable = v1.WorkspaceStatusAvailable
	WorkspaceStatusStopping  = v1.WorkspaceStatusStopping
	WorkspaceStatusStopped   = v1.WorkspaceStatusStopped
	WorkspaceStatusStarting  = v1.WorkspaceStatusStarting
	WorkspaceStatusDeleting  = v1.WorkspaceStatusDeleting
	WorkspaceStatusFailed    = v1.WorkspaceStatusFailed
	WorkspaceStatusUnknown   = v1.WorkspaceStatusUnknown
)

// Why a workspace stopped.
const (
	WorkspaceStopCauseRequested           = v1.WorkspaceStopCauseRequested
	WorkspaceStopCauseExpired             = v1.WorkspaceStopCauseExpired
	WorkspaceStopCauseGuestShutdown       = v1.WorkspaceStopCauseGuestShutdown
	WorkspaceStopCauseGuestReset          = v1.WorkspaceStopCauseGuestReset
	WorkspaceStopCauseMachineExited       = v1.WorkspaceStopCauseMachineExited
	WorkspaceStopCauseExecutionLost       = v1.WorkspaceStopCauseExecutionLost
	WorkspaceStopCauseHostIsolated        = v1.WorkspaceStopCauseHostIsolated
	WorkspaceStopCauseHostMemoryExhausted = v1.WorkspaceStopCauseHostMemoryExhausted
)

// Whether all writes reached the disks before a workspace stopped.
const (
	WorkspaceStopDurabilityConfirmed   = v1.WorkspaceStopDurabilityConfirmed
	WorkspaceStopDurabilityUnconfirmed = v1.WorkspaceStopDurabilityUnconfirmed
)

// Why a directory is not mounted.
const (
	DirectoryUnmountedReasonRemoved       = v1.DirectoryUnmountedReasonRemoved
	DirectoryUnmountedReasonCovered       = v1.DirectoryUnmountedReasonCovered
	DirectoryUnmountedReasonNotADirectory = v1.DirectoryUnmountedReasonNotADirectory
	DirectoryUnmountedReasonStorageFull   = v1.DirectoryUnmountedReasonStorageFull
	DirectoryUnmountedReasonUnknown       = v1.DirectoryUnmountedReasonUnknown
)

// The disks a [StorageObservation] can be about.
const (
	StorageObservationTargetWritableLayer = v1.StorageObservationTargetWritableLayer
	StorageObservationTargetVolume        = v1.StorageObservationTargetVolume
)

// Whether a workspace responds.
const (
	GuestConditionResponding   = v1.GuestConditionResponding
	GuestConditionUnresponsive = v1.GuestConditionUnresponsive
)

// Whether a workspace is short of memory.
const (
	GuestMemoryConditionNormal    = v1.GuestMemoryConditionNormal
	GuestMemoryConditionSaturated = v1.GuestMemoryConditionSaturated
)

// Why there is no default account.
const (
	GuestAccountUnavailableReasonNotFound     = v1.GuestAccountUnavailableReasonNotFound
	GuestAccountUnavailableReasonNoHome       = v1.GuestAccountUnavailableReasonNoHome
	GuestAccountUnavailableReasonPrivileged   = v1.GuestAccountUnavailableReasonPrivileged
	GuestAccountUnavailableReasonLookupFailed = v1.GuestAccountUnavailableReasonLookupFailed
)

// The basic rules of a network policy.
const (
	NetworkModePublicInternet = v1.NetworkModePublicInternet
	NetworkModeDenyAll        = v1.NetworkModeDenyAll
)

// How DNS queries reach a resolver.
const (
	ResolverPathTypeDirect = v1.ResolverPathTypeDirect
	ResolverPathTypeEgress = v1.ResolverPathTypeEgress
)

// Volumes.
type (
	// Volume is storage that outlives the workspaces it is bound to.
	Volume = v1.Volume
	// VolumeStatus is the status of a volume.
	VolumeStatus = v1.VolumeStatus
	// CreateVolumeRequest describes a new volume. Only SizeGib is required.
	CreateVolumeRequest = v1.CreateVolumeRequest
)

// The statuses of a volume. To see whether a volume is in use, look at its
// WorkspaceID and not for [VolumeStatusAttached].
const (
	VolumeStatusCreating  = v1.VolumeStatusCreating
	VolumeStatusAvailable = v1.VolumeStatusAvailable
	VolumeStatusAttached  = v1.VolumeStatusAttached
	VolumeStatusResizing  = v1.VolumeStatusResizing
	VolumeStatusDeleting  = v1.VolumeStatusDeleting
	VolumeStatusFailed    = v1.VolumeStatusFailed
	VolumeStatusLost      = v1.VolumeStatusLost
	VolumeStatusUnknown   = v1.VolumeStatusUnknown
)

// Templates and Packs.
type (
	// CatalogOwner is who publishes a template or Pack.
	CatalogOwner = v1.CatalogOwner
	// Template is the root file system workspaces start from.
	Template = v1.Template
	// TemplateRevision is one immutable version of a template.
	TemplateRevision = v1.TemplateRevision
	// TemplateRevisionStatus is the status of a template revision.
	TemplateRevisionStatus = v1.TemplateRevisionStatus
	// TemplateWithRevision is a new template with its first revision.
	TemplateWithRevision = v1.TemplateWithRevision
	// LatestTemplateRevision is a summary of a revision.
	LatestTemplateRevision = v1.LatestTemplateRevision
	// TemplateProcess holds settings for processes of a revision.
	TemplateProcess = v1.TemplateProcess
	// TemplateTag is a tag of a template.
	TemplateTag = v1.TemplateTag
	// PlatformDirectories are the directories an image declares for one
	// architecture.
	PlatformDirectories = v1.PlatformDirectories
	// RevisionDeliveryState tells whether a zone can run a revision now.
	RevisionDeliveryState = v1.RevisionDeliveryState
	// RevisionSelectionState tells whether new workspaces can use a revision.
	RevisionSelectionState = v1.RevisionSelectionState
	// CreateTemplateRequest registers an image as a new template.
	CreateTemplateRequest = v1.CreateTemplateRequest
	// CreateTemplateRevisionRequest registers an image as a new revision.
	CreateTemplateRevisionRequest = v1.CreateTemplateRevisionRequest
	// SetTemplateTagRequest points a tag at a revision. Set either
	// ExpectedRevision or ExpectAbsent.
	SetTemplateTagRequest = v1.SetTemplateTagRequest

	// Pack is read-only software that can be mounted into any workspace.
	Pack = v1.Pack
	// PackRevision is one immutable version of a Pack.
	PackRevision = v1.PackRevision
	// PackTag is a tag of a Pack.
	PackTag = v1.PackTag
	// CreatePackRequest registers an image as a new Pack.
	CreatePackRequest = v1.CreatePackRequest
	// CreatePackRevisionRequest registers an image as a new revision.
	CreatePackRevisionRequest = v1.CreatePackRevisionRequest
	// SetPackTagRequest points a tag at a revision. Set either
	// ExpectedRevision or ExpectAbsent.
	SetPackTagRequest = v1.SetPackTagRequest

	// RegistryCredential allows pushing to one image repository.
	RegistryCredential = v1.RegistryCredential
	// CreateRegistryCredentialRequest selects the repository to push to.
	CreateRegistryCredentialRequest = v1.CreateRegistryCredentialRequest
)

// Who publishes a template or Pack.
const (
	CatalogOwnerPlatform     = v1.CatalogOwnerPlatform
	CatalogOwnerOrganization = v1.CatalogOwnerOrganization
)

// The statuses of a template revision.
const (
	TemplateRevisionStatusPending    = v1.TemplateRevisionStatusPending
	TemplateRevisionStatusBuilding   = v1.TemplateRevisionStatusBuilding
	TemplateRevisionStatusPublishing = v1.TemplateRevisionStatusPublishing
	TemplateRevisionStatusReady      = v1.TemplateRevisionStatusReady
	TemplateRevisionStatusDisabled   = v1.TemplateRevisionStatusDisabled
	TemplateRevisionStatusFailed     = v1.TemplateRevisionStatusFailed
	TemplateRevisionStatusDeleting   = v1.TemplateRevisionStatusDeleting
)

// Whether a zone can run a revision now.
const (
	RevisionDeliveryStateReady    = v1.RevisionDeliveryStateReady
	RevisionDeliveryStateNotReady = v1.RevisionDeliveryStateNotReady
	RevisionDeliveryStateUnknown  = v1.RevisionDeliveryStateUnknown
)

// Whether new workspaces can use a revision.
const (
	RevisionSelectionStateSelectable    = v1.RevisionSelectionStateSelectable
	RevisionSelectionStateNotSelectable = v1.RevisionSelectionStateNotSelectable
)

// Builds.
type (
	// Build is a build of a template or Pack.
	Build = v1.Build
	// BuildKind is what a build produces.
	BuildKind = v1.BuildKind
	// BuildStatus is the status of a build.
	BuildStatus = v1.BuildStatus
	// BuildSource is where the content of a build comes from.
	BuildSource = v1.BuildSource
	// BuildSourceType is an archive or an image.
	BuildSourceType = v1.BuildSourceType
	// BuildFailure tells why a build failed.
	BuildFailure = v1.BuildFailure
	// BuildFailureCode names the reason of a failed build.
	BuildFailureCode = v1.BuildFailureCode
	// BuildResult is what a build registered.
	BuildResult = v1.BuildResult
	// BuildBaseImage is an image a build started from.
	BuildBaseImage = v1.BuildBaseImage
	// BuildLogs is a part of the log of a build.
	BuildLogs = v1.BuildLogs
	// CreateBuildRequest describes a build for [BuildsService.Create].
	CreateBuildRequest = v1.CreateBuildRequest
	// CreateBuildSource is the source of a [CreateBuildRequest].
	CreateBuildSource = v1.BuildSourceInput
	// StartBuildRequest is what a build may use and nobody can read afterwards.
	StartBuildRequest = v1.StartBuildRequest
	// RegistryLogin is an account of a registry a build pulls images from.
	RegistryLogin = v1.BuildRegistryLoginInput
)

// What a build produces.
const (
	BuildKindTemplate = v1.BuildKindTemplate
	BuildKindPack     = v1.BuildKindPack
)

// Where the content of a build comes from.
const (
	BuildSourceTypeArchive = v1.BuildSourceTypeArchive
	BuildSourceTypeImage   = v1.BuildSourceTypeImage
)

// The statuses of a build.
const (
	BuildStatusPreparing     = v1.BuildStatusPreparing
	BuildStatusAwaitingStart = v1.BuildStatusAwaitingStart
	BuildStatusBuilding      = v1.BuildStatusBuilding
	BuildStatusPublishing    = v1.BuildStatusPublishing
	BuildStatusRegistering   = v1.BuildStatusRegistering
	BuildStatusSucceeded     = v1.BuildStatusSucceeded
	BuildStatusFailed        = v1.BuildStatusFailed
	BuildStatusCanceled      = v1.BuildStatusCanceled
)

// Why a build failed.
const (
	BuildFailureCodeSourceInvalid        = v1.BuildFailureCodeSourceInvalid
	BuildFailureCodeStartTimeout         = v1.BuildFailureCodeStartTimeout
	BuildFailureCodeBuildFailed          = v1.BuildFailureCodeBuildFailed
	BuildFailureCodeBuildTimeout         = v1.BuildFailureCodeBuildTimeout
	BuildFailureCodeImageInvalid         = v1.BuildFailureCodeImageInvalid
	BuildFailureCodeRegistrationRejected = v1.BuildFailureCodeRegistrationRejected
	BuildFailureCodeQuotaExceeded        = v1.BuildFailureCodeQuotaExceeded
	BuildFailureCodeCapacityUnavailable  = v1.BuildFailureCodeCapacityUnavailable
	BuildFailureCodePlatformError        = v1.BuildFailureCodePlatformError
)

// Exposures, egresses, resolvers and zones.
type (
	// Exposure is a public HTTPS address for a port of a workspace.
	Exposure = v1.Exposure
	// ExposureStatus is the status of an exposure.
	ExposureStatus = v1.ExposureStatus

	// Egress is a proxy or tunnel workspaces can send traffic through.
	Egress = v1.Egress
	// EgressProtocol is the protocol of an egress.
	EgressProtocol = v1.EgressProtocol
	// EgressSocks5 is a SOCKS5 server.
	EgressSocks5 = v1.EgressSocks5
	// EgressTLS holds the TLS settings of an egress.
	EgressTLS = v1.EgressTLS
	// EgressWireGuard is a WireGuard tunnel.
	EgressWireGuard = v1.EgressWireGuard
	// EgressShadowsocks is a Shadowsocks server.
	EgressShadowsocks = v1.EgressShadowsocks
	// ShadowsocksMethod is the encryption method of a Shadowsocks server.
	ShadowsocksMethod = v1.ShadowsocksMethod
	// CreateEgressRequest describes a new egress. Set the field that belongs
	// to the protocol.
	CreateEgressRequest = v1.CreateEgressRequest
	// ReplaceEgressRequest is the complete new configuration of an egress,
	// secrets included.
	ReplaceEgressRequest = v1.ReplaceEgressRequest
	// EgressSocks5Input is the SOCKS5 server to use.
	EgressSocks5Input = v1.EgressSocks5Input
	// EgressTLSInput turns TLS on for a SOCKS5 server. The zero value uses
	// the defaults.
	EgressTLSInput = v1.EgressTLSInput
	// EgressWireGuardInput is the WireGuard tunnel to use.
	EgressWireGuardInput = v1.EgressWireGuardInput
	// EgressShadowsocksInput is the Shadowsocks server to use.
	EgressShadowsocksInput = v1.EgressShadowsocksInput

	// Resolver is a DNS server workspaces can use.
	Resolver = v1.Resolver
	// ResolverProtocol is the protocol of a resolver.
	ResolverProtocol = v1.ResolverProtocol
	// ResolverAddress is the address of a DNS server.
	ResolverAddress = v1.ResolverAddress
	// ResolverHTTPS is a DNS-over-HTTPS server.
	ResolverHTTPS = v1.ResolverHTTPS
	// CreateResolverRequest describes a new resolver. Set the field that
	// belongs to the protocol.
	CreateResolverRequest = v1.CreateResolverRequest
	// ReplaceResolverRequest is the complete new configuration of a resolver.
	ReplaceResolverRequest = v1.ReplaceResolverRequest

	// Zone is an availability zone.
	Zone = v1.Zone
	// ZoneStatus is the status of a zone.
	ZoneStatus = v1.ZoneStatus
)

// The statuses of an exposure.
const (
	ExposureStatusActive  = v1.ExposureStatusActive
	ExposureStatusRevoked = v1.ExposureStatusRevoked
)

// The protocols of an egress.
const (
	EgressProtocolSocks5      = v1.EgressProtocolSocks5
	EgressProtocolWireGuard   = v1.EgressProtocolWireguard
	EgressProtocolShadowsocks = v1.EgressProtocolShadowsocks
)

// The encryption methods of a Shadowsocks server.
const (
	ShadowsocksMethodAES128GCM        = v1.ShadowsocksMethodN2022Blake3Aes128Gcm
	ShadowsocksMethodAES256GCM        = v1.ShadowsocksMethodN2022Blake3Aes256Gcm
	ShadowsocksMethodChaCha20Poly1305 = v1.ShadowsocksMethodN2022Blake3Chacha20Poly1305
)

// The protocols of a resolver.
const (
	ResolverProtocolUDP   = v1.ResolverProtocolUDP
	ResolverProtocolTCP   = v1.ResolverProtocolTCP
	ResolverProtocolTLS   = v1.ResolverProtocolTLS
	ResolverProtocolHTTPS = v1.ResolverProtocolHTTPS
)

// The statuses of a zone.
const (
	ZoneStatusAvailable = v1.ZoneStatusAvailable
	ZoneStatusDraining  = v1.ZoneStatusDraining
)
