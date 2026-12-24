package kibotos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

const (
	// prepareWait is how long the server waits until the workspace of a build
	// is ready, when a request needs it.
	prepareWait = 30 * time.Second
	// followWait is how long one request waits for new text of a log.
	followWait = time.Minute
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
	// Secrets are available to RUN --mount=type=secret,id=NAME. A value has at
	// least four characters. Every one of its characters is a * in the log.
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

	// User is the account processes of a template run as. The default is the
	// one the image names. An image that would run as root needs AddUser, even
	// if User is set.
	User string
	// AddUser adds an account to an image that would run as root, which a
	// template cannot. The account is always called "user".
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

// Create creates a build. Go on with [BuildsService.Upload], unless the source
// is an image, and [BuildsService.Start].
func (s *BuildsService) Create(ctx context.Context, req CreateBuildRequest, opts ...RequestOption) (*Build, error) {
	return fetch[Build](ctx, s.client, opts)(v1.NewCreateBuildRequest(s.client.server, nil, req))
}

// List returns one page of builds, zone by zone and the oldest first.
func (s *BuildsService) List(ctx context.Context, req ListBuildsRequest, opts ...RequestOption) (*Page[Build], error) {
	return fetch[Page[Build]](ctx, s.client, opts)(v1.NewListBuildsRequest(s.client.server, &v1.ListBuildsParams{
		Kind: optional(req.Kind), Status: optional(req.Status), Zone: optional(req.Zone),
		Limit: optional(req.Limit), PageToken: optional(req.PageToken),
	}))
}

// Pages iterates over all pages. Use it instead of Iter to see which zones
// did not answer.
func (s *BuildsService) Pages(ctx context.Context, req ListBuildsRequest, opts ...RequestOption) iter.Seq2[*Page[Build], error] {
	return pages(req.PageToken, func(token string) (*Page[Build], error) {
		req.PageToken = token
		return s.List(ctx, req, opts...)
	})
}

// Iter iterates over all builds, zone by zone and the oldest first.
func (s *BuildsService) Iter(ctx context.Context, req ListBuildsRequest, opts ...RequestOption) iter.Seq2[Build, error] {
	return items(s.Pages(ctx, req, opts...))
}

// Get returns a build.
func (s *BuildsService) Get(ctx context.Context, id string, opts ...RequestOption) (*Build, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Build](ctx, s.client, opts)(v1.NewGetBuildRequest(s.client.server, id))
}

// Upload sends the archive of a build: a tar file, plain or compressed with
// gzip, xz or zstd. It waits until the build is ready for it. Uploading again
// replaces the archive.
func (s *BuildsService) Upload(ctx context.Context, id string, archive io.Reader, opts ...RequestOption) error {
	if err := needID(id); err != nil {
		return err
	}
	options, err := collect(opts)
	if err != nil {
		return err
	}
	var target *uploadTarget
	u := &upload{client: s.client, repeatable: true}
	u.with = func(ctx context.Context, call func(uploadTarget) error) error {
		for first := target == nil; ; first = true {
			if target == nil {
				if target, err = s.uploadTarget(ctx, id, options); err != nil {
					return sessionError{err}
				}
				options.idempotencyKey = "" // it would only return the same credential again
			}
			err := call(*target)
			if first || !matches(err, func(e *APIError) bool { return e.Status == http.StatusUnauthorized }) {
				return err
			}
			target = nil // the credential has expired
		}
	}
	return u.run(ctx, archive)
}

// uploadTarget asks where to send the archive.
func (s *BuildsService) uploadTarget(ctx context.Context, id string, options requestOptions) (*uploadTarget, error) {
	grant, err := whenPrepared[v1.BuildUpload](ctx, s.client, options, func() (*http.Request, error) {
		return v1.NewCreateBuildUploadRequest(s.client.server, id, nil)
	})
	if err != nil {
		return nil, err
	}
	address, err := url.Parse(grant.URL)
	if err != nil || address.Host == "" || address.User != nil || address.Scheme != "https" && (address.Scheme != "http" || !strings.HasPrefix(s.client.server, "http://")) {
		return nil, errors.New("kibotos: the API returned an invalid address for the upload")
	}
	return &uploadTarget{url: address, credential: grant.Credential, maxBody: int64(grant.MaxRequestBodyBytes)}, nil
}

// whenPrepared repeats a request that needs the workspace of a build until the
// workspace is ready.
func whenPrepared[T any](ctx context.Context, c *Client, options requestOptions, request func() (*http.Request, error)) (*T, error) {
	options.attemptTimeout, options.waiting = prepareWait+c.waitGrace, true
	for {
		answer, err := doRequest[T](ctx, c, options)(request())
		if err == nil || ctx.Err() != nil || !IsWaitTimeout(err) && !errors.Is(err, context.DeadlineExceeded) {
			return answer, err
		}
		if err := c.pause(ctx, 0, err); err != nil {
			return nil, err
		}
	}
}

// Start starts a build, after its archive was uploaded if it has one. It waits
// until the build is ready for it. A build that was started before is returned
// as it is, and keeps the secrets it has.
func (s *BuildsService) Start(ctx context.Context, id string, req StartBuildRequest, opts ...RequestOption) (*Build, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	options, err := collect(opts)
	if err != nil {
		return nil, err
	}
	return whenPrepared[Build](ctx, s.client, options, func() (*http.Request, error) {
		return v1.NewStartBuildRequest(s.client.server, id, nil, req)
	})
}

// Cancel cancels a build that has not ended.
func (s *BuildsService) Cancel(ctx context.Context, id string, opts ...RequestOption) (*Build, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Build](ctx, s.client, opts)(v1.NewCancelBuildRequest(s.client.server, id, nil))
}

// Wait waits until a build has one of the statuses, by default
// [BuildStatusSucceeded]. Without a deadline in the context it waits as long
// as the build takes. When the build can no longer reach any of them, the
// error matches [IsUnexpectedStatus].
func (s *BuildsService) Wait(ctx context.Context, id string, statuses ...BuildStatus) (*Build, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	if len(statuses) == 0 {
		statuses = []BuildStatus{BuildStatusSucceeded}
	}
	return wait[Build](ctx, s.client, waiter[BuildStatus]{
		kind: ResourceKindBuild, id: id, statuses: statuses,
		request: func(statuses []BuildStatus, seconds *int) (*http.Request, error) {
			return v1.NewWaitBuildRequest(s.client.server, id, &v1.WaitBuildParams{Status: statuses, Timeout: seconds})
		},
		load: func() (*http.Request, error) { return v1.NewGetBuildRequest(s.client.server, id) },
	})
}

// Logs returns a part of the log.
func (s *BuildsService) Logs(ctx context.Context, id string, req BuildLogsRequest, opts ...RequestOption) (*BuildLogs, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	options, err := collect(opts)
	if err != nil {
		return nil, err
	}
	if s.client.timeout > 0 {
		options.attemptTimeout = s.client.timeout + req.Wait
	}
	return doRequest[BuildLogs](ctx, s.client, options)(v1.NewGetBuildLogsRequest(s.client.server, id, &v1.GetBuildLogsParams{
		Offset: optional(req.Offset), Timeout: optional(int(math.Ceil(req.Wait.Seconds()))),
	}))
}

// FollowLogs writes the log to w until the build has ended. Of a build that has
// ended before, only the last 100 KiB are left.
func (s *BuildsService) FollowLogs(ctx context.Context, id string, w io.Writer) error {
	offset := 0
	for {
		asked := time.Now()
		part, err := s.Logs(ctx, id, BuildLogsRequest{Offset: offset, Wait: followWait})
		if err != nil {
			return err
		}
		if _, err := io.WriteString(w, part.Data); err != nil {
			return err
		}
		if part.Complete {
			return nil
		}
		if part.NextOffset <= offset && time.Since(asked) < time.Second {
			// It did not wait for new text.
			if err := s.client.pause(ctx, 0, nil); err != nil {
				return err
			}
		}
		offset = part.NextOffset
	}
}

// run builds something from the beginning to the end. The options are for the
// request that creates the build.
func (s *BuildsService) run(ctx context.Context, kind BuildKind, req BuildRequest, opts []RequestOption) (*BuildResult, error) {
	sources := 0
	for _, given := range []bool{req.Dir != "", req.FS != nil, req.Archive != nil, req.Image != ""} {
		if given {
			sources++
		}
	}
	if sources != 1 {
		return nil, errors.New("kibotos: a build needs exactly one of Dir, FS, Archive and Image")
	}
	dir, containerfile := req.FS, req.Containerfile
	if req.Dir != "" {
		if _, err := os.Stat(req.Dir); err != nil {
			return nil, err
		}
		dir, containerfile = os.DirFS(req.Dir), filepath.ToSlash(containerfile)
	}
	if dir != nil {
		// Better now than after a workspace was started for the build.
		found, err := findContainerfile(dir, containerfile)
		if err != nil {
			return nil, err
		}
		containerfile = found
	}
	source := CreateBuildSource{
		Type: BuildSourceTypeArchive, Containerfile: containerfile, Target: req.Target, BuildArgs: req.Args, NoCache: req.NoCache,
	}
	if req.Image != "" {
		source.Type, source.Image = BuildSourceTypeImage, req.Image
	}
	build, err := s.Create(ctx, CreateBuildRequest{
		Kind: kind, Source: source, DisplayName: req.DisplayName, Description: req.Description, RevisionOf: req.RevisionOf,
		Tags: req.Tags, Zone: req.Zone, User: req.User, AddUser: req.AddUser, Shell: req.Shell,
		BuilderResources: req.Resources,
	}, opts...)
	if err != nil {
		return nil, err
	}
	if req.OnCreate != nil {
		req.OnCreate(build)
	}

	if source.Type == BuildSourceTypeArchive {
		if err := s.send(ctx, build.ID, req.Archive, dir, containerfile); err != nil {
			return nil, s.abandon(ctx, build.ID, err)
		}
	}
	if _, err := s.Start(ctx, build.ID, StartBuildRequest{Secrets: req.Secrets, RegistryLogins: req.RegistryLogins}); err != nil {
		return nil, s.abandon(ctx, build.ID, err)
	}
	var logErr error
	if req.Log != nil {
		logErr = s.FollowLogs(ctx, build.ID, req.Log)
	}
	ended, err := s.Wait(ctx, build.ID)
	if err != nil {
		// The timeout is the deadline of ctx, which can be reported a moment
		// before ctx says so itself.
		var timeout *WaitTimeoutError
		if ctx.Err() == nil && !errors.As(err, &timeout) && !IsUnexpectedStatus(err) {
			return nil, fmt.Errorf("kibotos: build %s: %w", build.ID, err)
		}
		return nil, s.abandon(ctx, build.ID, err)
	}
	if ended.Result == nil {
		return nil, fmt.Errorf("kibotos: build %s succeeded without a result", build.ID)
	}
	if logErr != nil {
		return ended.Result, fmt.Errorf("kibotos: build %s succeeded, but its log is not complete: %w", build.ID, logErr)
	}
	return ended.Result, nil
}

// send uploads the archive, or the directory if there is none.
func (s *BuildsService) send(ctx context.Context, id string, archive io.Reader, dir fs.FS, containerfile string) error {
	if archive == nil {
		reader, writer := io.Pipe()
		done := make(chan struct{})
		go func() {
			defer close(done)
			writer.CloseWithError(ArchiveDir(ctx, writer, dir, containerfile))
		}()
		defer func() {
			reader.Close()
			<-done
		}()
		archive = reader
	}
	return s.Upload(ctx, id, archive)
}

// abandon returns why a build has no result. A build that still runs is
// canceled.
func (s *BuildsService) abandon(ctx context.Context, id string, cause error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cancelTimeout)
	defer cancel()
	build, err := s.Get(cleanup, id)
	if err == nil && (build.Status == BuildStatusFailed || build.Status == BuildStatusCanceled) {
		return &BuildError{Build: build}
	}
	_, _ = s.Cancel(cleanup, id)
	return fmt.Errorf("kibotos: build %s: %w", id, cause)
}
