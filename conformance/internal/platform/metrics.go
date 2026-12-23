package platform

import (
	"net/http"
	"time"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

func (s *Server) metricsOperations() map[string]handler {
	return map[string]handler{"getWorkspaceMetrics": s.getWorkspaceMetrics}
}

const maxPoints = 1000

// stepOf is the length of a step for a range.
func stepOf(span time.Duration) time.Duration {
	switch {
	case span < time.Hour:
		return 5 * time.Second
	case span < 7*24*time.Hour:
		return time.Minute
	}
	return 15 * time.Minute
}

// getWorkspaceMetrics answers a steady load. It also serves workspaces that
// were deleted.
func (s *Server) getWorkspaceMetrics(c *call) (reply, error) {
	w := s.workspaceByID(c.PathValue("id"))
	if w == nil {
		return reply{}, notFound("workspace")
	}
	end := time.Now().UTC()
	if text := c.URL.Query().Get("end"); text != "" {
		end, _ = time.Parse(time.RFC3339, text)
	}
	start := end.Add(-5 * time.Minute)
	if text := c.URL.Query().Get("start"); text != "" {
		start, _ = time.Parse(time.RFC3339, text)
	}
	if !start.Before(end) {
		return reply{}, invalid("start", "start must be before end.")
	}
	step := stepOf(end.Sub(start))
	metrics := v1.WorkspaceMetrics{EarliestTime: &w.CreatedAt, StepSeconds: int(step.Seconds()), Guest: []v1.WorkspaceGuestMetricsPoint{}, Host: []v1.WorkspaceHostMetricsPoint{}}
	for at := start; at.Before(end) && len(metrics.Host) < maxPoints; at = at.Add(step) {
		metrics.Host = append(metrics.Host, v1.WorkspaceHostMetricsPoint{Time: at, CPUCores: pointer(float32(0.25)), MemoryBytes: pointer(512 << 20)})
		metrics.Guest = append(metrics.Guest, v1.WorkspaceGuestMetricsPoint{
			Time: at, CPUCount: w.Resources.Vcpus, CPUUsedPercent: 12.5, MemoryTotalBytes: w.Resources.MemoryMib << 20, MemoryUsedBytes: 512 << 20,
			MemoryCacheBytes: 64 << 20, DiskTotalBytes: w.Resources.DiskMib << 20, DiskUsedBytes: 1 << 30,
		})
	}
	return reply{http.StatusOK, metrics}, nil
}
