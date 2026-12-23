package platform

import (
	"net/http"
	"slices"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

const defaultZone = "global-1"

var zones = []v1.Zone{
	{ID: defaultZone, Region: "global", DisplayName: "Global 1", Country: pointer("JP"), Description: pointer("Tokyo, Japan"), Default: true, Status: "available"},
	{ID: "global-2", Region: "global", DisplayName: "Global 2", Country: pointer("DE"), Description: nil, Status: "available"},
	{ID: "global-3", Region: "global", DisplayName: "Global 3", Status: "draining"},
}

func (s *Server) zoneOperations() map[string]handler {
	return map[string]handler{"listZones": s.listZones}
}

func (s *Server) listZones(c *call) (reply, error) {
	data, next, err := page(s, c, zones, func(zone v1.Zone) string { return zone.ID })
	if err != nil {
		return reply{}, err
	}
	return reply{http.StatusOK, v1.ZonePage{Data: data, NextPageToken: next}}, nil
}

func zoneByID(id string) *v1.Zone {
	for i := range zones {
		if zones[i].ID == id {
			return &zones[i]
		}
	}
	return nil
}

// createIn returns the zone a new resource goes to.
func (s *Server) createIn(requested *string) (string, error) {
	id := value(requested, defaultZone)
	zone := zoneByID(id)
	switch {
	case zone == nil:
		return "", fail(http.StatusForbidden, "zone_not_permitted", "The zone does not exist or is not permitted for this API key.")
	case zone.Status == "draining":
		return "", fail(http.StatusConflict, "zone_draining", "The zone takes no new resources.")
	}
	return id, s.reachable(id)
}

// reachable fails while a test keeps the zone unavailable.
func (s *Server) reachable(zone string) error {
	if slices.Contains(s.control.Settings().UnavailableZones, zone) {
		return fail(http.StatusServiceUnavailable, "zone_unavailable", "The zone is temporarily unavailable.")
	}
	return nil
}
