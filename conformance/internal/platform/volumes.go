package platform

import (
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

const maxVolumes = 4

type volume struct {
	v1.Volume
	sequence int64
	deleted  bool
}

func (s *Server) volumeOperations() map[string]handler {
	return map[string]handler{
		"createVolume": s.createVolume,
		"listVolumes":  s.listVolumes,
		"getVolume":    s.getVolume,
		"updateVolume": s.updateVolume,
		"resizeVolume": s.resizeVolume,
		"deleteVolume": s.deleteVolume,
		"waitVolume":   s.waitVolume,
	}
}

func (s *Server) createVolume(c *call) (reply, error) {
	request, err := read[v1.CreateVolumeRequest](c)
	if err != nil {
		return reply{}, err
	}
	zone, err := s.createIn(request.Zone)
	if err != nil {
		return reply{}, err
	}
	if request.SizeGib < 1 {
		return reply{}, invalid("size_gib", "size_gib must be positive.")
	}
	if err := checkLabels(labelsOf(request.Labels)); err != nil {
		return reply{}, err
	}
	now := time.Now().UTC()
	v := &volume{sequence: s.next(), Volume: v1.Volume{
		ID: newID("vol"), Name: request.Name, Zone: zone, Labels: labelsOf(request.Labels), SizeGib: request.SizeGib, CreatedAt: now, UpdatedAt: now,
	}}
	s.volumes = append(s.volumes, v)
	s.changeVolume(v, "creating", func() { v.Status = "available" })
	return reply{http.StatusAccepted, v.Volume}, nil
}

func (s *Server) listVolumes(c *call) (reply, error) {
	filter, unavailable, err := s.listZonesOf(c)
	if err != nil {
		return reply{}, err
	}
	attached := c.URL.Query().Get("attached")
	matching := slices.DeleteFunc(slices.Clone(s.volumes), func(v *volume) bool {
		return v.deleted || !s.listed(v.Zone, filter) || !c.matchesLabels(v.Labels) ||
			attached != "" && attached != strconv.FormatBool(v.WorkspaceID != nil)
	})
	matching, next, err := page(s, c, matching, func(v *volume) string { return byZone(v.Zone, v.sequence) })
	if err != nil {
		return reply{}, err
	}
	data := []v1.Volume{}
	for _, v := range matching {
		data = append(data, v.Volume)
	}
	return reply{http.StatusOK, v1.VolumePage{Data: data, NextPageToken: next, UnavailableZones: unavailable}}, nil
}

func (s *Server) getVolume(c *call) (reply, error) {
	v, err := s.volume(c)
	if err != nil {
		return reply{}, err
	}
	return reply{http.StatusOK, v.Volume}, nil
}

func (s *Server) updateVolume(c *call) (reply, error) {
	request, err := read[v1.UpdateVolumeRequest](c)
	if err != nil {
		return reply{}, err
	}
	v, err := s.volume(c)
	if err != nil {
		return reply{}, err
	}
	labels, err := patchLabels(v.Labels, request.Labels)
	if err != nil {
		return reply{}, err
	}
	if c.sent("name") {
		v.Name = request.Name
	}
	v.Labels, v.UpdatedAt = labels, time.Now().UTC()
	return reply{http.StatusOK, v.Volume}, nil
}

func (s *Server) resizeVolume(c *call) (reply, error) {
	request, err := read[v1.ResizeVolumeRequest](c)
	if err != nil {
		return reply{}, err
	}
	v, err := s.volume(c)
	if err != nil {
		return reply{}, err
	}
	switch {
	case v.Status != "available":
		return reply{}, invalidState(v.Status)
	case request.SizeGib <= v.SizeGib:
		return reply{}, invalid("size_gib", "A volume can only grow.")
	}
	s.changeVolume(v, "resizing", func() { v.Status, v.SizeGib = "available", request.SizeGib })
	return reply{http.StatusAccepted, v.Volume}, nil
}

func (s *Server) deleteVolume(c *call) (reply, error) {
	v, err := s.volume(c)
	if err != nil {
		return reply{}, err
	}
	if v.WorkspaceID != nil {
		return reply{}, fail(http.StatusConflict, "volume_attached", "The volume is bound to a workspace.").with("workspace_id", *v.WorkspaceID)
	}
	if v.Status != "deleting" {
		s.removeVolume(v)
	}
	return reply{http.StatusAccepted, v.Volume}, nil
}

func (s *Server) waitVolume(c *call) (reply, error) {
	v, err := s.volume(c)
	if err != nil {
		return reply{}, err
	}
	wanted := c.URL.Query()["status"]
	reached, err := s.await(c, func() bool {
		return v.deleted || v.Status == "failed" || v.Status == "lost" || slices.Contains(wanted, string(v.Status))
	})
	switch {
	case err != nil:
		return reply{}, err
	case v.deleted:
		return reply{}, notFound("volume")
	case !reached:
		return reply{}, fail(http.StatusRequestTimeout, "wait_timeout", "The volume did not reach the requested status in time.").with("volume", v.Volume)
	case !slices.Contains(wanted, string(v.Status)):
		return reply{}, fail(http.StatusConflict, "unexpected_status", "The volume reached a status it does not leave by itself.").with("volume", v.Volume)
	}
	return reply{http.StatusOK, v.Volume}, nil
}

// changeVolume puts v into a passing status and ends it a moment later.
func (s *Server) changeVolume(v *volume, status v1.VolumeStatus, end func()) {
	v.Status, v.UpdatedAt = status, time.Now().UTC()
	s.notify()
	time.AfterFunc(s.control.Settings().Transition(), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if v.Status == status {
			end()
			v.UpdatedAt = time.Now().UTC()
			s.notify()
		}
	})
}

func (s *Server) removeVolume(v *volume) {
	v.WorkspaceID = nil
	s.changeVolume(v, "deleting", func() { v.deleted = true })
}

func (v *volume) release() { v.WorkspaceID, v.UpdatedAt = nil, time.Now().UTC() }

func (s *Server) volume(c *call) (*volume, error) {
	v := s.volumeByID(c.PathValue("id"))
	if v == nil {
		return nil, notFound("volume")
	}
	return v, s.reachable(v.Zone)
}

func (s *Server) volumeByID(id string) *volume {
	for _, v := range s.volumes {
		if v.ID == id && !v.deleted {
			return v
		}
	}
	return nil
}

// bindVolumes makes inputs the volumes of w. Nothing changes when one of them
// cannot be bound.
func (s *Server) bindVolumes(w *workspace, inputs []v1.WorkspaceVolumeInput) error {
	if len(inputs) > maxVolumes {
		return invalid("volumes", "A workspace has at most four volumes.")
	}
	bindings := []v1.WorkspaceVolume{}
	for _, input := range inputs {
		binding := v1.WorkspaceVolume{ID: input.ID, MountPath: value(input.MountPath, "/data"), DeleteWithWorkspace: value(input.DeleteWithWorkspace, false)}
		v := s.volumeByID(input.ID)
		switch {
		case v == nil:
			return notFound("volume")
		case v.Zone != w.Zone:
			return fail(http.StatusBadRequest, "zone_mismatch", "The volume must belong to the zone of the workspace.")
		case v.WorkspaceID != nil && *v.WorkspaceID != w.ID:
			return fail(http.StatusConflict, "volume_attached", "The volume is bound to another workspace.").with("workspace_id", *v.WorkspaceID)
		case v.WorkspaceID == nil && v.Status != "available":
			return invalidState(v.Status)
		case !path.IsAbs(binding.MountPath) || path.Clean(binding.MountPath) != binding.MountPath || binding.MountPath == "/":
			return invalid("mount_path", "mount_path must be a clean absolute path below /.")
		case slices.ContainsFunc(bindings, func(other v1.WorkspaceVolume) bool {
			return other.ID == binding.ID || within(other.MountPath, binding.MountPath) || within(binding.MountPath, other.MountPath)
		}):
			return invalid("volumes", "Volumes must differ and mount paths must not be nested.")
		}
		bindings = append(bindings, binding)
	}
	for _, binding := range w.Volumes {
		s.volumeByID(binding.ID).release()
	}
	for _, binding := range bindings {
		v := s.volumeByID(binding.ID)
		v.WorkspaceID = &w.ID
	}
	w.Volumes, w.Volume = bindings, nil
	if len(bindings) == 1 {
		w.Volume = &bindings[0]
	}
	return nil
}

// within reports whether a path is directory or below it.
func within(path, directory string) bool {
	return path == directory || strings.HasPrefix(path, directory+"/")
}
