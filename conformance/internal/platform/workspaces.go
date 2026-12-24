package platform

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
)

// workspace is a Workspace and what runs in it.
type workspace struct {
	v1.Workspace
	sequence   int64
	generation int
	deleted    bool
	guest      *guest.Guest
	// change counts status changes, so that a timer that fires late can tell
	// that its change was overtaken.
	change  int
	timeout *time.Timer
}

func (s *Server) workspaceOperations() map[string]handler {
	return map[string]handler{
		"createWorkspace": s.createWorkspace,
		"listWorkspaces":  s.listWorkspaces,
		"getWorkspace":    s.getWorkspace,
		"deleteWorkspace": s.deleteWorkspace,
		"startWorkspace":  s.startWorkspace,
		"stopWorkspace":   s.stopWorkspace,
		"waitWorkspace":   s.waitWorkspace,
	}
}

func (s *Server) createWorkspace(c *call) (reply, error) {
	request, err := read[v1.CreateWorkspaceRequest](c)
	if err != nil {
		return reply{}, err
	}
	zone, err := s.createIn(request.Zone)
	if err != nil {
		return reply{}, err
	}
	if err := checkLabels(labelsOf(request.Labels)); err != nil {
		return reply{}, err
	}
	template, revision, err := s.selectTemplate(request.Template, zone)
	if err != nil {
		return reply{}, err
	}
	packs, err := s.selectPacks(list(request.Packs))
	if err != nil {
		return reply{}, err
	}
	directories := list(request.Directories)
	if err := checkDirectories(directories); err != nil {
		return reply{}, err
	}
	bindings := list(request.Volumes)
	if request.Volume != nil {
		if len(bindings) > 0 {
			return reply{}, invalid("volume", "Set volume or volumes, not both.")
		}
		bindings = append(bindings, *request.Volume)
	}
	w := s.newWorkspace(zone, template.ID, revision.ID)
	w.Name, w.Labels, w.Packs, w.Directories = request.Name, labelsOf(request.Labels), packs, directories
	if err := w.resize(request.Resources); err != nil {
		return reply{}, err
	}
	if request.Network != nil {
		if request.Network.DrainSeconds != nil {
			return reply{}, invalid("network.drain_seconds", "A new workspace has no connections to drain.")
		}
		policy := v1.WorkspaceNetworkInput{
			Mode: request.Network.Mode, Allow: request.Network.Allow, Deny: request.Network.Deny,
			Egresses: request.Network.Egresses, Resolvers: request.Network.Resolvers,
		}
		if err := s.setNetwork(w, policy); err != nil {
			return reply{}, err
		}
	}
	if err := s.bindVolumes(w, bindings); err != nil {
		return reply{}, err
	}
	s.setStatus(w, "creating")
	s.setTimeout(w, request.Timeout)
	s.later(w, func() {
		if template.ID == brokenTemplate {
			s.failWorkspace(w, "start_failed", "The workspace could not be started.")
			return
		}
		s.boot(w)
	})
	return reply{http.StatusAccepted, w.Workspace}, nil
}

// newWorkspace returns a workspace with the defaults of the contract. It is not
// known to anyone before its status is set.
func (s *Server) newWorkspace(zone, templateID, revision string) *workspace {
	now := time.Now().UTC()
	return &workspace{sequence: s.next(), guest: guest.New(s.control.Settings), Workspace: v1.Workspace{
		ID: newID("wks"), Zone: zone, Labels: map[string]string{}, CreatedAt: now, UpdatedAt: now,
		Template:              v1.WorkspaceTemplate{ID: templateID, Revision: revision},
		Packs:                 []v1.WorkspacePack{},
		Resources:             v1.WorkspaceResources{Vcpus: 1, MemoryMib: 1024, DiskMib: 20480},
		Directories:           []string{},
		DirectoriesRevision:   1,
		DirectoryObservations: []v1.WorkspaceDirectory{},
		StorageObservations:   []v1.StorageObservation{},
		Volumes:               []v1.WorkspaceVolume{},
		Network:               v1.WorkspaceNetwork{Mode: "public_internet", Allow: []string{}, Deny: []string{}, Egresses: []v1.NetworkEgressRule{}, Resolvers: []v1.NetworkResolverRule{}},
	}}
}

func (s *Server) listWorkspaces(c *call) (reply, error) {
	filter, unavailable, err := s.listZonesOf(c)
	if err != nil {
		return reply{}, err
	}
	query := c.URL.Query()
	matching := slices.DeleteFunc(slices.Clone(s.workspaces), func(w *workspace) bool {
		condition := v1.GuestCondition(query.Get("guest_condition"))
		return w.deleted || !s.listed(w.Zone, filter) || !c.matchesLabels(w.Labels) ||
			query.Get("status") != "" && query.Get("status") != string(w.Status) ||
			condition != "" && (w.GuestObservation == nil || w.GuestObservation.Condition != condition)
	})
	matching, next, err := page(s, c, matching, func(w *workspace) string { return byZone(w.Zone, w.sequence) })
	if err != nil {
		return reply{}, err
	}
	data := []v1.Workspace{}
	for _, w := range matching {
		data = append(data, w.Workspace)
	}
	return reply{http.StatusOK, v1.WorkspacePage{Data: data, NextPageToken: next, UnavailableZones: unavailable}}, nil
}

func (s *Server) getWorkspace(c *call) (reply, error) {
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	return reply{http.StatusOK, w.Workspace}, nil
}

func (s *Server) deleteWorkspace(c *call) (reply, error) {
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	if w.Status != "deleting" {
		s.remove(w)
	}
	return reply{http.StatusAccepted, w.Workspace}, nil
}

func (s *Server) startWorkspace(c *call) (reply, error) {
	request, err := read[v1.StartWorkspaceRequest](c)
	if err != nil {
		return reply{}, err
	}
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	if !w.atRest() {
		return reply{}, invalidState(w.Status)
	}
	s.setStatus(w, "starting")
	w.Failure, w.LastStop = nil, nil
	s.followTags(w)
	s.setTimeout(w, request.Timeout)
	s.later(w, func() { s.boot(w) })
	return reply{http.StatusAccepted, w.Workspace}, nil
}

func (s *Server) stopWorkspace(c *call) (reply, error) {
	if _, err := read[v1.StopWorkspaceRequest](c); err != nil {
		return reply{}, err
	}
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	switch w.Status {
	case "stopping":
	case "available", "creating", "starting":
		s.stop(w, "requested")
	default:
		return reply{}, invalidState(w.Status)
	}
	return reply{http.StatusAccepted, w.Workspace}, nil
}

func (s *Server) waitWorkspace(c *call) (reply, error) {
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	wanted := c.URL.Query()["status"]
	reached, err := s.await(c, func() bool {
		return w.deleted || w.Status == "failed" || slices.Contains(wanted, string(w.Status))
	})
	switch {
	case err != nil:
		return reply{}, err
	case w.deleted:
		return reply{}, notFound("workspace")
	case !reached:
		return reply{}, fail(http.StatusRequestTimeout, "wait_timeout", "The workspace did not reach the requested status in time.").with("workspace", w.Workspace)
	case !slices.Contains(wanted, string(w.Status)):
		return reply{}, fail(http.StatusConflict, "unexpected_status", "The workspace reached a status it does not leave by itself.").with("workspace", w.Workspace)
	}
	return reply{http.StatusOK, w.Workspace}, nil
}

// await releases the lock until done holds or the timeout of a wait request
// has passed, and reports which of the two it was.
func (s *Server) await(c *call, done func() bool) (bool, error) {
	seconds := 30
	if text := c.URL.Query().Get("timeout"); text != "" {
		seconds, _ = strconv.Atoi(text)
		if seconds < 1 || seconds > 60 {
			return false, invalid("timeout", "timeout must be between 1 and 60 seconds.")
		}
	}
	return s.awaitFor(c, time.Duration(seconds)*time.Second, done)
}

// awaitFor is await with a timeout of its own.
func (s *Server) awaitFor(c *call, patience time.Duration, done func() bool) (bool, error) {
	timeout := time.After(patience)
	for !done() {
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-changed:
			s.mu.Lock()
		case <-timeout:
			s.mu.Lock()
			return done(), nil
		case <-c.Context().Done():
			s.mu.Lock()
			return false, c.Context().Err()
		}
	}
	return true, nil
}

// workspace finds the workspace a request names.
func (s *Server) workspace(c *call) (*workspace, error) {
	w := s.workspaceByID(c.PathValue("id"))
	if w == nil || w.deleted {
		return nil, notFound("workspace")
	}
	return w, s.reachable(w.Zone)
}

func (s *Server) workspaceByID(id string) *workspace {
	for _, w := range s.workspaces {
		if w.ID == id {
			return w
		}
	}
	return nil
}

// atRest reports whether nothing runs, so that the configuration may change.
func (w *workspace) atRest() bool { return w.Status == "stopped" || w.Status == "failed" }

func (s *Server) setStatus(w *workspace, status v1.WorkspaceStatus) {
	if status == "creating" {
		s.workspaces = append(s.workspaces, w)
	}
	w.change++
	w.Status, w.UpdatedAt = status, time.Now().UTC()
	s.notify()
}

// later runs the end of a transition unless another change comes first.
func (s *Server) later(w *workspace, end func()) {
	change := w.change
	time.AfterFunc(s.control.Settings().Transition(), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if w.change == change {
			end()
		}
	})
}

// boot starts a new execution. Every execution has a generation of its own.
func (s *Server) boot(w *workspace) {
	w.generation++
	w.guest.Boot()
	now := time.Now().UTC()
	w.GuestObservation = &v1.GuestObservation{
		Condition: "responding", ObservedAt: now, MemoryCondition: pointer(v1.GuestMemoryCondition("normal")),
		DefaultAccount: &v1.GuestDefaultAccount{Name: guest.User, Available: true},
		ProcessLimits:  &v1.GuestProcessLimits{}, Tmpfs: []v1.GuestTmpfsUsage{{Path: "/run", SizeBytes: 64 << 20, UsedBytes: 4096}},
	}
	w.DirectoryObservations = []v1.WorkspaceDirectory{}
	for _, directory := range w.Directories {
		w.DirectoryObservations = append(w.DirectoryObservations, v1.WorkspaceDirectory{Path: directory, Mounted: true, RetainsData: true})
	}
	w.Network.Applied = pointer(true)
	for _, binding := range w.Volumes {
		s.volumeByID(binding.ID).Status = "attached"
	}
	s.setStatus(w, "available")
}

// stop ends the execution of w.
func (s *Server) stop(w *workspace, cause v1.WorkspaceStopCause) {
	s.halt(w)
	w.LastStop = &v1.WorkspaceStop{Cause: cause}
	s.setStatus(w, "stopping")
	s.later(w, func() {
		w.LastStop.Durability = pointer(v1.WorkspaceStopDurability("confirmed"))
		s.setStatus(w, "stopped")
	})
	s.loseBuild(w)
}

// halt ends what runs in w and revokes its sessions.
func (s *Server) halt(w *workspace) {
	s.sessions.Revoke(w.ID)
	w.end()
	w.GuestObservation, w.Network.Applied, w.Timeout = nil, nil, nil
	for _, binding := range w.Volumes {
		if v := s.volumeByID(binding.ID); v != nil && v.Status == "attached" {
			v.Status = "available"
		}
	}
}

func (w *workspace) end() {
	w.change++
	if w.timeout != nil {
		w.timeout.Stop()
		w.timeout = nil
	}
	w.guest.Halt()
}

func (s *Server) failWorkspace(w *workspace, code, message string) {
	s.halt(w)
	w.Failure = &v1.Failure{Code: code, Message: message}
	s.setStatus(w, "failed")
	s.loseBuild(w)
}

func (s *Server) remove(w *workspace) {
	s.halt(w)
	s.setStatus(w, "deleting")
	s.later(w, func() {
		for _, binding := range w.Volumes {
			if v := s.volumeByID(binding.ID); v != nil {
				if binding.DeleteWithWorkspace {
					s.removeVolume(v)
				} else {
					v.release()
				}
			}
		}
		w.deleted = true
		s.notify()
	})
	s.loseBuild(w)
}

// setTimeout replaces the expiration policy. A start without one stops the
// workspace after an hour; zero seconds turn the expiration off.
func (s *Server) setTimeout(w *workspace, input *v1.WorkspaceTimeoutInput) {
	if w.timeout != nil {
		w.timeout.Stop()
		w.timeout, w.Timeout = nil, nil
	}
	if input == nil {
		input = &v1.WorkspaceTimeoutInput{Seconds: 3600}
	}
	if input.Seconds == 0 {
		return
	}
	lifetime := time.Duration(input.Seconds) * time.Second
	policy := &v1.WorkspaceTimeout{Action: value(input.Action, "stop"), ExpiresAt: time.Now().UTC().Add(lifetime)}
	w.Timeout = policy
	w.timeout = time.AfterFunc(lifetime, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case w.Timeout != policy:
		case policy.Action == "delete":
			s.remove(w)
		default:
			s.stop(w, "expired")
		}
	})
}

// Restart ends the execution of a workspace and starts the next one, as after
// a crash. It is a control of the tests.
func (s *Server) Restart(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.workspaceByID(id)
	if w == nil || w.deleted {
		return notFound("workspace")
	}
	if w.Status != "available" {
		return invalidState(w.Status)
	}
	s.halt(w)
	s.boot(w)
	s.loseBuild(w)
	return nil
}

// Fail puts a workspace into the status failed.
func (s *Server) Fail(id, code, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.workspaceByID(id)
	if w == nil || w.deleted {
		return notFound("workspace")
	}
	s.failWorkspace(w, code, message)
	return nil
}

// Guest returns the inside of a workspace.
func (s *Server) Guest(id string) *guest.Guest {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.workspaceByID(id); w != nil {
		return w.guest
	}
	return nil
}
