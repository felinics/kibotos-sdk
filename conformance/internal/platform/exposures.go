package platform

import (
	"net/http"
	"slices"
	"time"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

type exposure struct {
	v1.Exposure
	sequence int64
}

func (s *Server) exposureOperations() map[string]handler {
	return map[string]handler{
		"createExposure": s.createExposure,
		"listExposures":  s.listExposures,
		"getExposure":    s.getExposure,
		"revokeExposure": s.revokeExposure,
	}
}

const maxExposureSeconds = 24 * 3600

func (s *Server) createExposure(c *call) (reply, error) {
	request, err := read[v1.CreateExposureRequest](c)
	if err != nil {
		return reply{}, err
	}
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	ttl := value(request.TTLSeconds, 3600)
	switch {
	case request.Port < 1 || request.Port > 65535:
		return reply{}, invalid("port", "port must be between 1 and 65535.")
	case ttl < 1 || ttl > maxExposureSeconds:
		return reply{}, invalid("ttl_seconds", "ttl_seconds is out of range.")
	case w.Status != "available":
		return reply{}, invalidState(w.Status)
	}
	now := time.Now().UTC()
	id := newID("exp")
	e := &exposure{sequence: s.next(), Exposure: v1.Exposure{
		ID: id, WorkspaceID: w.ID, Port: request.Port, Status: "active", CreatedAt: now, ExpiresAt: now.Add(time.Duration(ttl) * time.Second),
		URL: "https://" + id[len(id)-16:] + ".exposure.example.com",
	}}
	s.exposures = append(s.exposures, e)
	return reply{http.StatusCreated, e.Exposure}, nil
}

// expire revokes an exposure whose time has passed.
func (e *exposure) expire() {
	if e.Status == "active" && time.Now().After(e.ExpiresAt) {
		e.Status, e.RevokedAt = "revoked", &e.ExpiresAt
	}
}

func (s *Server) listExposures(c *call) (reply, error) {
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	revoked := c.URL.Query().Get("include_revoked") == "true"
	matching := slices.DeleteFunc(slices.Clone(s.exposures), func(e *exposure) bool {
		e.expire()
		return e.WorkspaceID != w.ID || e.Status == "revoked" && !revoked
	})
	matching, next, err := page(s, c, matching, func(e *exposure) string { return byZone(w.Zone, e.sequence) })
	if err != nil {
		return reply{}, err
	}
	data := []v1.Exposure{}
	for _, e := range matching {
		data = append(data, e.Exposure)
	}
	return reply{http.StatusOK, v1.ExposurePage{Data: data, NextPageToken: next}}, nil
}

func (s *Server) getExposure(c *call) (reply, error) {
	e, err := s.exposure(c)
	if err != nil {
		return reply{}, err
	}
	return reply{http.StatusOK, e.Exposure}, nil
}

func (s *Server) revokeExposure(c *call) (reply, error) {
	e, err := s.exposure(c)
	if err != nil {
		return reply{}, err
	}
	if e.Status != "revoked" {
		e.Status, e.RevokedAt = "revoked", pointer(time.Now().UTC())
	}
	return reply{http.StatusOK, e.Exposure}, nil
}

func (s *Server) exposure(c *call) (*exposure, error) {
	w, err := s.workspace(c)
	if err != nil {
		return nil, err
	}
	for _, e := range s.exposures {
		if e.ID == c.PathValue("exposure_id") && e.WorkspaceID == w.ID {
			e.expire()
			return e, nil
		}
	}
	return nil, notFound("exposure")
}
