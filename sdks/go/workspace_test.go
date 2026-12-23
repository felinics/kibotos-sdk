package kibotos

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// One volume changes, and the others stay as they are.
func TestSingleVolume(t *testing.T) {
	data := VolumeMount{ID: "vol_data", MountPath: "/data", DeleteWithWorkspace: true}
	cache := VolumeMount{ID: "vol_cache", MountPath: "/cache"}
	for name, tt := range map[string]struct {
		before []VolumeMount
		call   func(*Workspace) error
		want   []VolumeMount // nil if nothing may be changed
		err    string
	}{
		"attach the first": {nil, func(ws *Workspace) error { return ws.AttachVolume(t.Context(), data) }, []VolumeMount{data}, ""},
		"attach another": {[]VolumeMount{data}, func(ws *Workspace) error { return ws.AttachVolume(t.Context(), cache) },
			[]VolumeMount{data, cache}, ""},
		"attach again": {[]VolumeMount{data, cache}, func(ws *Workspace) error {
			return ws.AttachVolume(t.Context(), VolumeMount{ID: data.ID, MountPath: "/other"})
		}, []VolumeMount{{ID: data.ID, MountPath: "/other"}, cache}, ""},
		"detach one":      {[]VolumeMount{data, cache}, func(ws *Workspace) error { return ws.DetachVolume(t.Context(), cache.ID) }, []VolumeMount{data}, ""},
		"detach the last": {[]VolumeMount{data}, func(ws *Workspace) error { return ws.DetachVolume(t.Context(), data.ID) }, []VolumeMount{}, ""},
		"detach a volume that is not attached": {[]VolumeMount{data}, func(ws *Workspace) error { return ws.DetachVolume(t.Context(), cache.ID) },
			nil, `volume "vol_cache" is not attached to workspace ws_1`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			volumes, changes := tt.before, 0
			answer := func(w http.ResponseWriter) {
				body := WorkspaceData{ID: "ws_1", Volumes: []WorkspaceVolume{}}
				for _, v := range volumes {
					body.Volumes = append(body.Volumes, WorkspaceVolume{ID: v.ID, MountPath: v.MountPath, DeleteWithWorkspace: v.DeleteWithWorkspace})
				}
				writeJSON(w, 200, body)
			}
			f.mux.HandleFunc("GET /v1/workspaces/ws_1", func(w http.ResponseWriter, r *http.Request) { answer(w) })
			f.mux.HandleFunc("PUT /v1/workspaces/ws_1/volumes", func(w http.ResponseWriter, r *http.Request) {
				var request v1.SetWorkspaceVolumesRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Volumes == nil {
					t.Errorf("request %+v, %v", request, err)
				}
				volumes, changes = request.Volumes, changes+1
				answer(w)
			})
			err := tt.call(f.ws)
			if tt.want == nil {
				if err == nil || !strings.Contains(err.Error(), tt.err) || changes != 0 {
					t.Errorf("%v after %d changes, want %q", err, changes, tt.err)
				}
				return
			}
			if err != nil || changes != 1 || !slices.Equal(volumes, tt.want) || len(f.ws.Volumes) != len(tt.want) {
				t.Errorf("volumes %+v after %d changes, %v; the handle has %+v", volumes, changes, err, f.ws.Volumes)
			}
		})
	}
}
