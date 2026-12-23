package platform

import (
	"net/http"
	"path"
	"strings"
	"time"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

func (s *Server) workspaceConfigOperations() map[string]handler {
	return map[string]handler{
		"updateWorkspace":         s.updateWorkspace,
		"setWorkspaceTimeout":     s.setWorkspaceTimeout,
		"setWorkspaceDirectories": s.setWorkspaceDirectories,
		"setWorkspacePacks":       s.setWorkspacePacks,
		"setWorkspaceNetwork":     s.setWorkspaceNetwork,
		"attachWorkspaceVolume":   s.attachWorkspaceVolume,
		"detachWorkspaceVolume":   s.detachWorkspaceVolume,
		"setWorkspaceVolumes":     s.setWorkspaceVolumes,
	}
}

func (s *Server) updateWorkspace(c *call) (reply, error) {
	request, err := read[v1.UpdateWorkspaceRequest](c)
	if err != nil {
		return reply{}, err
	}
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	labels, err := patchLabels(w.Labels, request.Labels)
	if err != nil {
		return reply{}, err
	}
	if request.Resources != nil {
		if !w.atRest() {
			return reply{}, invalidState(w.Status)
		}
		if value(request.Resources.DiskMib, w.Resources.DiskMib) < w.Resources.DiskMib {
			return reply{}, invalid("resources.disk_mib", "The root disk can only grow.")
		}
		if err := w.resize(request.Resources); err != nil {
			return reply{}, err
		}
	}
	w.Labels = labels
	if c.sent("name") {
		w.Name = request.Name
	}
	w.UpdatedAt = time.Now().UTC()
	return reply{http.StatusOK, w.Workspace}, nil
}

func (w *workspace) resize(input *v1.WorkspaceResourcesInput) error {
	if input == nil {
		return nil
	}
	next := v1.WorkspaceResources{
		Vcpus: value(input.Vcpus, w.Resources.Vcpus), MemoryMib: value(input.MemoryMib, w.Resources.MemoryMib), DiskMib: value(input.DiskMib, w.Resources.DiskMib),
	}
	if next.Vcpus < 1 || next.MemoryMib < 128 || next.DiskMib < 1 {
		return invalid("resources", "A workspace has at least 1 CPU and 128 MiB of memory.")
	}
	w.Resources = next
	return nil
}

func (s *Server) setWorkspaceTimeout(c *call) (reply, error) {
	request, err := read[v1.WorkspaceTimeoutInput](c)
	if err != nil {
		return reply{}, err
	}
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	if w.Status != "available" {
		return reply{}, invalidState(w.Status)
	}
	s.setTimeout(w, &request)
	return reply{http.StatusOK, w.Workspace}, nil
}

func (s *Server) setWorkspaceDirectories(c *call) (reply, error) {
	request, err := read[v1.SetWorkspaceDirectoriesRequest](c)
	if err != nil {
		return reply{}, err
	}
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	if err := checkDirectories(request.Directories); err != nil {
		return reply{}, err
	}
	if request.ExpectedDirectoriesRevision != w.DirectoriesRevision {
		return reply{}, conflict("The directories changed since they were read.").with("directories_revision", w.DirectoriesRevision)
	}
	w.Directories, w.DirectoriesRevision, w.UpdatedAt = request.Directories, w.DirectoriesRevision+1, time.Now().UTC()
	return reply{http.StatusOK, w.Workspace}, nil
}

func checkDirectories(directories []string) error {
	for i, directory := range directories {
		if !path.IsAbs(directory) || path.Clean(directory) != directory || directory == "/" {
			return invalid("directories", "A directory is a clean absolute path below /.")
		}
		for j, other := range directories {
			if i != j && (directory == other || strings.HasPrefix(directory, other+"/")) {
				return invalid("directories", "Directories must be distinct and not nested.")
			}
		}
	}
	return nil
}

func (s *Server) setWorkspacePacks(c *call) (reply, error) {
	request, err := read[v1.SetWorkspacePacksRequest](c)
	if err != nil {
		return reply{}, err
	}
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	packs, err := s.selectPacks(request.Packs)
	if err != nil {
		return reply{}, err
	}
	w.Packs, w.UpdatedAt = packs, time.Now().UTC()
	return reply{http.StatusOK, w.Workspace}, nil
}

func (s *Server) setWorkspaceNetwork(c *call) (reply, error) {
	request, err := read[v1.WorkspaceNetworkInput](c)
	if err != nil {
		return reply{}, err
	}
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	if w.Status == "deleting" {
		return reply{}, invalidState(w.Status)
	}
	if expected := request.ExpectedRevision; expected != nil && (w.Network.Revision == nil || *expected != *w.Network.Revision) {
		return reply{}, conflict("The network policy changed since it was read.").with("revision", w.Network.Revision)
	}
	if err := s.setNetwork(w, request); err != nil {
		return reply{}, err
	}
	w.UpdatedAt = time.Now().UTC()
	if w.Status != "available" {
		return reply{http.StatusOK, w.Workspace}, nil
	}
	// A running workspace confirms the policy a moment later.
	w.Network.Applied = pointer(false)
	revision := *w.Network.Revision
	time.AfterFunc(s.control.Settings().Transition(), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if w.Status == "available" && *w.Network.Revision == revision {
			w.Network.Applied = pointer(true)
			s.notify()
		}
	})
	return reply{http.StatusAccepted, w.Workspace}, nil
}

func (s *Server) attachWorkspaceVolume(c *call) (reply, error) {
	request, err := read[v1.WorkspaceVolumeInput](c)
	if err != nil {
		return reply{}, err
	}
	return s.rebind(c, func(w *workspace) ([]v1.WorkspaceVolumeInput, error) {
		if len(w.Volumes) > 0 {
			return nil, conflict("The workspace already has a volume.")
		}
		return []v1.WorkspaceVolumeInput{request}, nil
	})
}

func (s *Server) detachWorkspaceVolume(c *call) (reply, error) {
	return s.rebind(c, func(w *workspace) ([]v1.WorkspaceVolumeInput, error) {
		if len(w.Volumes) > 1 {
			return nil, conflict("The workspace has several volumes; replace the list instead.")
		}
		return nil, nil
	})
}

func (s *Server) setWorkspaceVolumes(c *call) (reply, error) {
	request, err := read[v1.SetWorkspaceVolumesRequest](c)
	if err != nil {
		return reply{}, err
	}
	return s.rebind(c, func(*workspace) ([]v1.WorkspaceVolumeInput, error) { return request.Volumes, nil })
}

// rebind changes the volumes of a workspace that does not run.
func (s *Server) rebind(c *call, change func(*workspace) ([]v1.WorkspaceVolumeInput, error)) (reply, error) {
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	if !w.atRest() {
		return reply{}, invalidState(w.Status)
	}
	bindings, err := change(w)
	if err != nil {
		return reply{}, err
	}
	if err := s.bindVolumes(w, bindings); err != nil {
		return reply{}, err
	}
	w.UpdatedAt = time.Now().UTC()
	return reply{http.StatusOK, w.Workspace}, nil
}
