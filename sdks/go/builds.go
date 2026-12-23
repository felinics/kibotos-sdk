package kibotos

import (
	"context"
	"io"
	"io/fs"
	"iter"
	"time"
)

// BuildsService builds templates and Packs step by step.
// [TemplatesService.Build] and [PacksService.Build] do it all in one call.
type BuildsService struct{ client *Client }

// ListBuildsRequest filters a list of builds.
type ListBuildsRequest struct {
	// Kind keeps the builds of templates or those of Packs.
	Kind BuildKind
	// Status keeps the builds with this status.
	Status BuildStatus
	// Zone keeps the builds of one zone.
	Zone string
	// Limit is the size of a page.
	Limit int
	// PageToken asks for the page after an earlier one.
	PageToken string
}

// BuildLogsRequest selects a part of a log.
type BuildLogsRequest struct {
	// Offset is where to start: NextOffset of the part before.
	Offset int
	// Wait is how long the server waits for new text, at most a minute.
	Wait time.Duration
}

// BuildRequest describes what [TemplatesService.Build] and
// [PacksService.Build] do. Set exactly one of Dir, FS, Archive and Image.
type BuildRequest struct {
	// Dir is a local directory with a Containerfile or Dockerfile. It is sent
	// as [ArchiveDir] writes it.
	Dir string
	// FS is like Dir for any file system.
	FS fs.FS
	// Archive is a tar file, plain or compressed with gzip, xz or zstd.
	Archive io.Reader
	// Image is an existing image that is converted, such as
	// "docker.io/library/python:3.12".
	Image string

	// Containerfile is the path of the Containerfile inside the source. The
	// default is Containerfile or Dockerfile.
	Containerfile string
	// Target is the stage to build. The default is the last one.
	Target string
	// Args are the values of ARG instructions. They stay visible in the image.
	Args map[string]string
	// NoCache runs every step again.
	NoCache bool
	// Secrets are available to RUN --mount=type=secret,id=NAME.
	Secrets map[string]string
	// RegistryLogins are accounts of private registries.
	RegistryLogins []RegistryLogin
	// Resources are those of the workspace the build runs in.
	Resources Resources

	// DisplayName is required for a new template or Pack.
	DisplayName string
	// Description is required for a new template or Pack.
	Description string
	// RevisionOf adds a revision to an existing template or Pack.
	RevisionOf string
	// Tags move to the new revision.
	Tags []string
	// Zone is where the template or Pack is created.
	Zone string

	// User is the account processes of a template run as.
	User string
	// AddUser adds the account "user" to an image that would run as root,
	// which a template cannot.
	AddUser bool
	// Shell is the shell of a template.
	Shell string

	// Log receives the log of the build while it runs.
	Log io.Writer
	// OnCreate is called once with the build that was created, before anything
	// is uploaded. Its ID is what follows or cancels the build from elsewhere.
	OnCreate func(*Build)
}

// BuildError is a build that failed or was canceled.
type BuildError struct {
	// Build is the build. Its Failure tells why it failed.
	Build *Build
}

// Error implements the error interface.
func (e *BuildError) Error() string {
	msg := "kibotos: build " + e.Build.ID + " " + string(e.Build.Status)
	if f := e.Build.Failure; f != nil {
		msg += ": " + string(f.Code) + ": " + f.Message
	}
	return msg
}

// Create creates a build. A build from an image starts by itself. For one from
// an archive go on with [BuildsService.Upload] and [BuildsService.Start].
func (s *BuildsService) Create(ctx context.Context, req CreateBuildRequest, opts ...RequestOption) (*Build, error) {
	panic(todo)
}

// List returns one page of builds, the newest first.
func (s *BuildsService) List(ctx context.Context, req ListBuildsRequest, opts ...RequestOption) (*Page[Build], error) {
	panic(todo)
}

// Iter iterates over all builds, the newest first.
func (s *BuildsService) Iter(ctx context.Context, req ListBuildsRequest, opts ...RequestOption) iter.Seq2[Build, error] {
	panic(todo)
}

// Get returns a build.
func (s *BuildsService) Get(ctx context.Context, id string, opts ...RequestOption) (*Build, error) {
	panic(todo)
}

// Upload sends the archive of a build: a tar file, plain or compressed with
// gzip, xz or zstd. It waits until the build is ready for it. Uploading again
// replaces the archive.
func (s *BuildsService) Upload(ctx context.Context, id string, archive io.Reader, opts ...RequestOption) error {
	panic(todo)
}

// Start starts a build whose archive was uploaded.
func (s *BuildsService) Start(ctx context.Context, id string, opts ...RequestOption) (*Build, error) {
	panic(todo)
}

// Cancel cancels a build that has not ended.
func (s *BuildsService) Cancel(ctx context.Context, id string, opts ...RequestOption) (*Build, error) {
	panic(todo)
}

// Wait waits until a build has one of the statuses, by default
// [BuildStatusSucceeded]. Without a deadline in the context it waits as long
// as the build takes. When the build can no longer reach any of them, the
// error matches [IsUnexpectedStatus].
func (s *BuildsService) Wait(ctx context.Context, id string, statuses ...BuildStatus) (*Build, error) {
	panic(todo)
}

// Logs returns a part of the log.
func (s *BuildsService) Logs(ctx context.Context, id string, req BuildLogsRequest, opts ...RequestOption) (*BuildLogs, error) {
	panic(todo)
}

// FollowLogs writes the log to w until the build has ended.
func (s *BuildsService) FollowLogs(ctx context.Context, id string, w io.Writer) error { panic(todo) }

func (s *BuildsService) run(ctx context.Context, kind BuildKind, req BuildRequest, opts []RequestOption) (*BuildResult, error) {
	panic(todo)
}
