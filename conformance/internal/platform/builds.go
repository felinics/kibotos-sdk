package platform

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/felinics/kibotos-sdk/conformance/internal/dataplane"
	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

const (
	archivePath    = "/var/lib/build/source"
	maxLogPart     = 256 << 10
	uploadPatience = 30 * time.Second
	minSecret      = 4
)

// build is a build and the workspace it runs in.
type build struct {
	v1.Build
	sequence  int64
	request   v1.CreateBuildRequest
	workspace *workspace
	content   []Entry          // what the archive held
	doomed    *v1.BuildFailure // how a test makes it fail while it prepares

	log      []byte
	logStart int // offset of log[0]
	ctx      context.Context
	stop     context.CancelFunc // called when the build has ended
}

func (s *Server) buildOperations() map[string]handler {
	return map[string]handler{
		"createBuild":       s.createBuild,
		"listBuilds":        s.listBuilds,
		"getBuild":          s.getBuild,
		"createBuildUpload": s.createBuildUpload,
		"startBuild":        s.startBuild,
		"cancelBuild":       s.cancelBuild,
		"waitBuild":         s.waitBuild,
		"getBuildLogs":      s.getBuildLogs,
	}
}

func (s *Server) createBuild(c *call) (reply, error) {
	request, err := read[v1.CreateBuildRequest](c)
	if err != nil {
		return reply{}, err
	}
	if err := checkBuild(request); err != nil {
		return reply{}, err
	}
	requested := request.Zone
	if request.RevisionOf != nil {
		zone, err := s.zoneOfRevision(request)
		if err != nil {
			return reply{}, err
		}
		if requested != nil && *requested != zone {
			return reply{}, fail(http.StatusBadRequest, "zone_mismatch", "The build must run in the zone of revision_of.")
		}
		requested = &zone
	} else if request.DisplayName == nil || request.Description == nil {
		return reply{}, invalid("display_name", "A new template or Pack needs display_name and description.")
	}
	zone, err := s.createIn(requested)
	if err != nil {
		return reply{}, err
	}
	source, now := request.Source, time.Now().UTC()
	b := &build{sequence: s.next(), request: request, Build: v1.Build{
		ID: newID("bld"), Kind: request.Kind, Status: "preparing", Zone: zone, CreatedAt: now, Tags: list(request.Tags),
		DisplayName: request.DisplayName, RevisionOf: request.RevisionOf,
		Source: v1.BuildSource{
			Type: source.Type, Image: source.Image, Containerfile: source.Containerfile, Target: source.Target,
			NoCache: value(source.NoCache, false), BuildArgs: labelsOf(source.BuildArgs),
		},
	}}
	b.ctx, b.stop = context.WithCancel(context.Background())
	if source.Type == "archive" {
		b.StartDeadlineAt = pointer(now.Add(s.startPatience()))
	}
	if len(s.failures) > 0 {
		b.doomed, s.failures = &s.failures[0], s.failures[1:]
	}
	s.builds = append(s.builds, b)
	go s.prepare(b)
	return reply{http.StatusAccepted, b.Build}, nil
}

// checkBuild applies the rules the contract states in prose.
func checkBuild(request v1.CreateBuildRequest) error {
	source := request.Source
	switch source.Type {
	case "image":
		if value(source.Image, "") == "" {
			return invalid("source.image", "An image source needs image.")
		}
		if source.Containerfile != nil || source.Target != nil || source.BuildArgs != nil || value(source.NoCache, false) {
			return invalid("source", "containerfile, target, build_args and no_cache are only for an archive.")
		}
	case "archive":
		if source.Image != nil {
			return invalid("source.image", "image is only for an image source.")
		}
	}
	if request.Kind != "template" && (request.Shell != nil || request.User != nil || value(request.AddUser, false)) {
		return invalid("kind", "shell, user and add_user are only for a template.")
	}
	if request.User != nil && runsAsRoot(*request.User) {
		return invalid("user", "user must name an account other than root.")
	}
	if shell := value(request.Shell, "/bin/sh"); !strings.HasPrefix(shell, "/") {
		return invalid("shell", "shell must be an absolute path.")
	}
	for name, secret := range labelsOf(request.Secrets) {
		if len(secret) < minSecret {
			return invalid("secrets", "The value of the secret "+name+" has fewer than 4 characters.")
		}
	}
	return nil
}

// zoneOfRevision finds the template or Pack that gets a new revision.
func (s *Server) zoneOfRevision(request v1.CreateBuildRequest) (string, error) {
	if request.Kind == "pack" {
		p, err := s.pack(*request.RevisionOf)
		if err != nil {
			return "", err
		}
		if p.Owner == platformOwner {
			return "", platformOwned()
		}
		return p.Zones[0], nil
	}
	t, err := s.template(*request.RevisionOf)
	if err != nil {
		return "", err
	}
	if t.Owner == platformOwner {
		return "", platformOwned()
	}
	return *t.Zone, nil
}

func (s *Server) listBuilds(c *call) (reply, error) {
	query := c.URL.Query()
	zone := query.Get("zone")
	if zone != "" {
		if zoneByID(zone) == nil {
			return reply{}, invalid("zone", "The zone does not exist.")
		}
		if err := s.reachable(zone); err != nil {
			return reply{}, err
		}
	}
	matching := slices.DeleteFunc(slices.Clone(s.builds), func(b *build) bool {
		return !s.listed(b.Zone, zone) || query.Get("kind") != "" && query.Get("kind") != string(b.Kind) ||
			query.Get("status") != "" && query.Get("status") != string(b.Status)
	})
	matching, next, err := page(s, c, matching, func(b *build) string { return fmt.Sprintf("%016d", newest-b.sequence) })
	if err != nil {
		return reply{}, err
	}
	data := []v1.Build{}
	for _, b := range matching {
		data = append(data, b.Build)
	}
	return reply{http.StatusOK, v1.BuildPage{Data: data, NextPageToken: next}}, nil
}

func (s *Server) getBuild(c *call) (reply, error) {
	b, err := s.build(c)
	if err != nil {
		return reply{}, err
	}
	return reply{http.StatusOK, b.Build}, nil
}

func (s *Server) createBuildUpload(c *call) (reply, error) {
	b, err := s.build(c)
	if err != nil {
		return reply{}, err
	}
	ready, err := s.awaitFor(c, uploadPatience, func() bool { return b.Status != "preparing" })
	switch {
	case err != nil:
		return reply{}, err
	case !ready:
		return reply{}, fail(http.StatusRequestTimeout, "wait_timeout", "The build is still preparing.").with("build", b.Build)
	case b.Status != "awaiting_source":
		return reply{}, fail(http.StatusConflict, "invalid_state", "The build no longer takes an archive.").with("current_status", b.Status)
	}
	settings := s.control.Settings()
	session := s.sessions.Issue(dataplane.Grant{
		WorkspaceID: b.workspace.ID, Guest: b.workspace.guest, Scopes: []string{dataplane.FilesWrite}, Lifetime: settings.SessionLifetime(),
	})
	target := s.sessions.Endpoint + "/v1/files?" + url.Values{"path": {archivePath}, "user": {"root"}}.Encode()
	return reply{http.StatusCreated, v1.BuildUpload{
		URL: target, Credential: session.Credential, ExpiresAt: session.ExpiresAt, MaxRequestBodyBytes: int(settings.MaxRequestBodyBytes),
	}}, nil
}

func (s *Server) startBuild(c *call) (reply, error) {
	b, err := s.build(c)
	if err != nil {
		return reply{}, err
	}
	if b.StartedAt == nil {
		if b.Status != "awaiting_source" {
			return reply{}, invalidState(b.Status)
		}
		s.begun(b)
		go s.work(b)
	}
	return reply{http.StatusAccepted, b.Build}, nil
}

func (s *Server) cancelBuild(c *call) (reply, error) {
	b, err := s.build(c)
	if err != nil {
		return reply{}, err
	}
	switch b.Status {
	case "canceled":
	case "registering", "succeeded", "failed":
		return reply{}, invalidState(b.Status)
	default:
		s.endBuild(b, "canceled")
	}
	return reply{http.StatusOK, b.Build}, nil
}

// buildOrder is the way of a build that succeeds.
var buildOrder = []v1.BuildStatus{"preparing", "awaiting_source", "building", "publishing", "registering", "succeeded"}

// canReach reports whether the build has or may still get a status.
func (b *build) canReach(status v1.BuildStatus) bool {
	switch {
	case b.Status == status:
		return true
	case b.EndedAt != nil:
		return false
	case status == "failed":
		return true
	case status == "canceled":
		return b.Status != "registering"
	case status == "awaiting_source" && b.Source.Type == "image":
		return false
	}
	return slices.Index(buildOrder, status) > slices.Index(buildOrder, b.Status)
}

func (s *Server) waitBuild(c *call) (reply, error) {
	b, err := s.build(c)
	if err != nil {
		return reply{}, err
	}
	wanted := c.URL.Query()["status"]
	lost := func() bool {
		return !slices.ContainsFunc(wanted, func(status string) bool { return b.canReach(v1.BuildStatus(status)) })
	}
	reached, err := s.await(c, func() bool { return slices.Contains(wanted, string(b.Status)) || lost() })
	switch {
	case err != nil:
		return reply{}, err
	case !reached:
		return reply{}, fail(http.StatusRequestTimeout, "wait_timeout", "The build did not reach the requested status in time.").with("build", b.Build)
	case lost():
		return reply{}, fail(http.StatusConflict, "unexpected_status", "The build can no longer reach the requested status.").with("build", b.Build)
	}
	return reply{http.StatusOK, b.Build}, nil
}

func (s *Server) getBuildLogs(c *call) (reply, error) {
	b, err := s.build(c)
	if err != nil {
		return reply{}, err
	}
	query := c.URL.Query()
	offset, _ := strconv.Atoi(query.Get("offset"))
	timeout, _ := strconv.Atoi(query.Get("timeout"))
	end := func() int { return b.logStart + len(b.log) }
	switch {
	case offset < 0 || offset > end():
		return reply{}, invalid("offset", "offset is not a position in the log.")
	case timeout < 0 || timeout > 60:
		return reply{}, invalid("timeout", "timeout must be between 0 and 60 seconds.")
	}
	if _, err := s.awaitFor(c, time.Duration(timeout)*time.Second, func() bool { return end() > offset || b.EndedAt != nil }); err != nil {
		return reply{}, err
	}
	offset = max(offset, b.logStart)
	data := b.log[offset-b.logStart:]
	if len(data) > maxLogPart {
		data = data[:maxLogPart]
		for len(data) > 0 && !utf8.Valid(data[max(0, len(data)-utf8.UTFMax):]) && !utf8.RuneStart(b.log[offset-b.logStart+len(data)]) {
			data = data[:len(data)-1]
		}
	}
	next := offset + len(data)
	return reply{http.StatusOK, v1.BuildLogs{Offset: offset, Data: string(data), NextOffset: next, Complete: b.EndedAt != nil && next == end()}}, nil
}

func (s *Server) build(c *call) (*build, error) {
	b := s.buildByID(c.PathValue("id"))
	if b == nil {
		return nil, notFound("build")
	}
	return b, s.reachable(b.Zone)
}

func (s *Server) buildByID(id string) *build {
	for _, b := range s.builds {
		if b.ID == id {
			return b
		}
	}
	return nil
}

// The rest is the build itself. It runs in goroutines that take Server.mu for
// every change and give up once the build has ended.

func (s *Server) setBuild(b *build, status v1.BuildStatus) {
	b.Status = status
	s.notify()
}

// step waits a moment, as the real work would, and then calls next with the
// lock held, unless the build has ended meanwhile. It reports whether it did.
func (s *Server) step(b *build, next func()) bool {
	select {
	case <-time.After(s.control.Settings().Transition()):
	case <-b.ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.EndedAt != nil {
		return false
	}
	next()
	return b.EndedAt == nil
}

// prepare starts the workspace of the build.
func (s *Server) prepare(b *build) {
	s.step(b, func() {
		if b.doomed != nil {
			s.failBuild(b, b.doomed.Code, b.doomed.Message, b.doomed.Retryable)
			return
		}
		w := s.newWorkspace(b.Zone, "ubuntu-24.04", "r2")
		w.Name = pointer("Build " + b.ID)
		w.Resources = v1.WorkspaceResources{Vcpus: 2, MemoryMib: 3072, DiskMib: 16384}
		if err := w.resize(b.request.BuilderResources); err != nil {
			s.failBuild(b, "quota_exceeded", err.Error(), false)
			return
		}
		b.workspace = w
		s.setStatus(w, "creating")
		s.later(w, func() {
			s.boot(w)
			if b.EndedAt != nil {
				return
			}
			b.WorkspaceID = &w.ID
			if b.Source.Type == "archive" {
				s.awaitSource(b)
				return
			}
			s.begun(b)
			go s.work(b)
		})
		s.notify()
	})
}

func (s *Server) startPatience() time.Duration {
	return time.Duration(s.control.Settings().BuildStartSeconds * float64(time.Second))
}

// awaitSource lets the build take its archive. The deadline to start it counts
// from here, however long it was preparing.
func (s *Server) awaitSource(b *build) {
	patience := s.startPatience()
	b.StartDeadlineAt = pointer(time.Now().UTC().Add(patience))
	s.setBuild(b, "awaiting_source")
	time.AfterFunc(patience, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if b.StartedAt == nil {
			s.failBuild(b, "source_timeout", "The build was not started in time.", false)
		}
	})
}

func (s *Server) begun(b *build) {
	b.StartedAt = pointer(time.Now().UTC())
	s.setBuild(b, "building")
}

// work builds the image, publishes it and registers the result.
func (s *Server) work(b *build) {
	image, failure := s.buildImage(b)
	if failure != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.failBuild(b, failure.code, failure.message, false)
		return
	}
	if !s.step(b, func() {
		s.setBuild(b, "publishing")
		s.logf(b, "publishing the image")
	}) {
		return
	}
	if !s.step(b, func() {
		if reason := image.refusal(b.request); reason != "" {
			s.failBuild(b, "image_invalid", "The image cannot be published: "+reason+".", false)
			return
		}
		s.setBuild(b, "registering")
	}) {
		return
	}
	s.step(b, func() {
		id, revision, err := s.register(b, image)
		if err != nil {
			s.failBuild(b, "registration_rejected", err.Error(), false)
			return
		}
		s.logf(b, "registered %s revision %s", id, revision)
		b.Result = &v1.BuildResult{ID: id, Revision: revision, BaseImages: image.bases}
		s.endBuild(b, "succeeded")
	})
}

// register makes the image a template or Pack, or a revision of one.
func (s *Server) register(b *build, image *image) (id, revision string, err error) {
	now, tags := time.Now().UTC(), b.Tags
	if b.Kind == "pack" {
		var p *pack
		if b.RevisionOf == nil {
			p = &pack{sequence: s.next(), Pack: v1.Pack{
				ID: newID("pck"), Owner: organizationOwner, Tags: map[string]string{}, Zones: []string{b.Zone}, ProvidedCapabilities: []string{},
			}}
			s.packs = append(s.packs, p)
		} else if p, err = s.pack(*b.RevisionOf); err != nil {
			return "", "", err
		}
		p.rename(b.request.DisplayName, b.request.Description)
		return p.ID, p.addRevision(tags...).ID, nil
	}
	var t *template
	if b.RevisionOf == nil {
		t = &template{sequence: s.next(), Template: v1.Template{
			ID: newID("tpl"), Owner: organizationOwner, Tags: map[string]string{}, Zone: &b.Zone, Zones: []string{b.Zone}, CreatedAt: &now,
		}}
		s.templates = append(s.templates, t)
	} else if t, err = s.template(*b.RevisionOf); err != nil {
		return "", "", err
	}
	t.rename(b.request.DisplayName, b.request.Description)
	return t.ID, s.addRevision(t, tags...).ID, nil
}

func (s *Server) failBuild(b *build, code v1.BuildFailureCode, message string, retryable bool) {
	if b.EndedAt == nil {
		s.logf(b, "error: %s", message)
		b.Failure = &v1.BuildFailure{Code: code, Message: b.mask(message), Retryable: retryable}
		s.endBuild(b, "failed")
	}
}

// endBuild sets the last status, forgets the secrets and deletes the
// workspace.
func (s *Server) endBuild(b *build, status v1.BuildStatus) {
	b.EndedAt = pointer(time.Now().UTC())
	b.request.Secrets, b.request.RegistryLogins = nil, nil
	b.stop()
	if b.workspace != nil && b.workspace.Status != "deleting" && !b.workspace.deleted {
		s.remove(b.workspace)
	}
	s.setBuild(b, status)
}

// FailNextBuild makes the next build that is created fail while it prepares.
// Several failures apply to one build each.
func (s *Server) FailNextBuild(code, message string, retryable bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures = append(s.failures, v1.BuildFailure{Code: v1.BuildFailureCode(code), Message: message, Retryable: retryable})
}

// FailBuild ends a build with a failure a test chose.
func (s *Server) FailBuild(id, code, message string, retryable bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buildByID(id)
	switch {
	case b == nil:
		return notFound("build")
	case b.EndedAt != nil:
		return invalidState(b.Status)
	}
	s.failBuild(b, v1.BuildFailureCode(code), message, retryable)
	return nil
}

// BuildContent returns the entries of the archive a build was started with.
func (s *Server) BuildContent(id string) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buildByID(id)
	if b == nil {
		return nil, notFound("build")
	}
	return append([]Entry{}, b.content...), nil
}

// newest is above every sequence number, so that a list can count down from it.
const newest = 1e15
