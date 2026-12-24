//go:build e2e

package e2e

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

func TestWorkspaceLifecycle(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	ws := newWorkspace(t, nil)
	check(t, ws.Status == kibotos.WorkspaceStatusAvailable && ws.Resources.Vcpus == 1, "created %+v", ws.WorkspaceData)

	need(t, ws.Update(ctx, kibotos.UpdateWorkspaceRequest{
		Name: kibotos.Some("renamed"), Labels: map[string]*string{"color": kibotos.Ptr("blue")},
	}))
	check(t, ws.Name != nil && *ws.Name == "renamed" && ws.Labels["color"] == "blue" && ws.Labels["e2e-run"] == run, "updated %+v", ws.WorkspaceData)
	need(t, ws.Update(ctx, kibotos.UpdateWorkspaceRequest{Name: kibotos.Null[string](), Labels: map[string]*string{"color": nil}}))
	_, colored := ws.Labels["color"]
	check(t, ws.Name == nil && !colored, "removed name and label: %+v", ws.WorkspaceData)

	need(t, ws.SetTimeout(ctx, kibotos.Timeout{Seconds: kibotos.NoTimeout}))
	check(t, ws.Timeout == nil, "still expires: %+v", ws.Timeout)
	need(t, ws.SetTimeout(ctx, kibotos.Timeout{Seconds: 900, Action: kibotos.TimeoutActionDelete}))
	check(t, ws.Timeout != nil && ws.Timeout.Action == kibotos.TimeoutActionDelete, "does not expire: %+v", ws.Timeout)

	need(t, ws.Files.WriteFile(ctx, "kept.txt", []byte("still here"), 0o644))
	need(t, ws.SetDirectories(ctx, []string{"/home/user/data"}))
	check(t, slices.Equal(ws.Directories, []string{"/home/user/data"}), "directories %v", ws.Directories)
	need(t, ws.SetDirectories(ctx, nil))

	need(t, ws.Stop(ctx))
	check(t, ws.Status == kibotos.WorkspaceStatusStopped, "stopped: %s", ws.Status)
	_, err := ws.Command("true").Output(ctx)
	check(t, kibotos.IsInvalidState(err), "a command in a stopped workspace: %v", err)
	need(t, ws.Update(ctx, kibotos.UpdateWorkspaceRequest{Resources: kibotos.Resources{Vcpus: 2}}))
	check(t, ws.Resources.Vcpus == 2, "resources %+v", ws.Resources)
	need(t, ws.Start(ctx, kibotos.WithStartTimeout(kibotos.Timeout{Seconds: 1200, Action: kibotos.TimeoutActionDelete}), kibotos.WithWaitTimeout(4*time.Minute)))
	data, err := ws.Files.ReadFile(ctx, "kept.txt")
	check(t, err == nil && string(data) == "still here", "after the restart: %q, %v", data, err)

	need(t, ws.Stop(ctx, kibotos.WithForce(), kibotos.WithoutWait()))
	need(t, ws.Wait(ctx, kibotos.WorkspaceStatusStopped))

	need(t, ws.Delete(ctx))
	eventually(t, "the deletion", func() bool {
		err := ws.Refresh(ctx)
		return kibotos.IsNotFound(err) || err == nil && ws.Status == kibotos.WorkspaceStatusDeleting
	})
}

func TestWorkspaceLists(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	group := map[string]string{"e2e-group": run + "-list"}
	var want []string
	for range 3 {
		ws := newWorkspace(t, func(req *kibotos.CreateWorkspaceRequest) {
			req.Labels = map[string]string{"e2e-run": run, "e2e-group": group["e2e-group"]}
		})
		want = append(want, ws.ID)
	}
	got := ids(t, client.Workspaces.Iter(ctx, kibotos.ListWorkspacesRequest{Labels: group, Limit: 1}), func(ws *kibotos.Workspace) string { return ws.ID })
	slices.Sort(want)
	slices.Sort(got)
	check(t, slices.Equal(got, want), "Iter returned %v, want %v", got, want)

	page, err := client.Workspaces.List(ctx, kibotos.ListWorkspacesRequest{
		Labels: group, Limit: 1, Status: kibotos.WorkspaceStatusAvailable, Zone: shared(t).Zone,
	})
	need(t, err)
	check(t, len(page.Data) == 1 && page.HasMore() && page.Token() != "", "first page %+v", page)
	pages := 0
	for page, err := range client.Workspaces.Pages(ctx, kibotos.ListWorkspacesRequest{Labels: group, Limit: 1}) {
		need(t, err)
		pages += len(page.Data)
	}
	check(t, pages == 3, "%d workspaces on all pages", pages)

	ws, err := client.Workspaces.Get(ctx, want[0])
	need(t, err)
	check(t, ws.ID == want[0] && ws.Status == kibotos.WorkspaceStatusAvailable, "Get %+v", ws.WorkspaceData)
	ref := client.Workspaces.Ref(want[0])
	out, err := ref.Command("echo", "ref").Output(ctx)
	check(t, err == nil && string(out) == "ref\n", "a command through Ref: %q, %v", out, err)

	_, err = client.Workspaces.Get(ctx, "wks_00000000000000000000000000")
	check(t, kibotos.IsNotFound(err) && !kibotos.IsRetryable(err), "a missing workspace: %v", err)
}

func TestWorkspaceWaitTimeout(t *testing.T) {
	t.Parallel()
	ws := shared(t)
	ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
	defer cancel()
	err := client.Workspaces.Ref(ws.ID).Wait(ctx, kibotos.WorkspaceStatusStopped)
	var timeout *kibotos.WaitTimeoutError
	if !errors.As(err, &timeout) || !kibotos.IsWaitTimeout(err) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait = %v", err)
	}
	last, ok := kibotos.ResourceFromError(err)
	check(t, ok && last.ID == ws.ID && last.Status == "available", "last state %+v", last)
	var apiErr *kibotos.APIError
	check(t, errors.As(err, &apiErr) && strings.Contains(err.Error(), ws.ID), "the error is %v", err)
}

func TestUnauthenticated(t *testing.T) {
	t.Parallel()
	stranger, err := kibotos.NewClient("not-a-key", kibotos.WithBaseURL(client.BaseURL()))
	need(t, err)
	_, err = stranger.Zones.List(t.Context(), kibotos.ListZonesRequest{})
	check(t, kibotos.IsUnauthenticated(err), "with a wrong key: %v", err)
}

func TestWorkspaceIdempotency(t *testing.T) {
	t.Parallel()
	key := kibotos.WithIdempotencyKey(randomHex(16))
	req := workspaceRequest(t.Name())
	var ids []string
	for range 2 {
		ws, err := client.Workspaces.Create(t.Context(), req, key, kibotos.WithoutWait(), kibotos.WithHeader("X-E2E", "1"))
		need(t, err)
		ids = append(ids, ws.ID)
		cleanup(t, func(ctx context.Context) error { return ws.Delete(ctx) })
	}
	check(t, ids[0] == ids[1], "the key created two workspaces: %v", ids)
}

func TestWorkspaceMetrics(t *testing.T) {
	t.Parallel()
	now := time.Now()
	metrics, err := shared(t).Metrics(t.Context(), kibotos.MetricsRequest{Start: now.Add(-time.Hour), End: now})
	need(t, err)
	check(t, metrics.StepSeconds > 0, "metrics %+v", metrics)
	_, err = shared(t).Metrics(t.Context(), kibotos.MetricsRequest{})
	need(t, err)
}

func TestWorkspacePacks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	pack := firstPack(t)
	ws := newWorkspace(t, func(req *kibotos.CreateWorkspaceRequest) { req.Packs = []kibotos.PackRef{{ID: pack}} })
	check(t, len(ws.Packs) == 1 && ws.Packs[0].ID == pack, "packs %+v", ws.Packs)
	need(t, ws.SetPacks(ctx, nil))
	check(t, len(ws.Packs) == 0, "packs %+v", ws.Packs)
}

func firstPack(t *testing.T) string {
	t.Helper()
	for pack, err := range client.Packs.Iter(t.Context(), kibotos.ListPacksRequest{Zone: shared(t).Zone}) {
		need(t, err)
		if pack.Owner == kibotos.CatalogOwnerPlatform && pack.DefaultRevision != "" {
			return pack.ID
		}
	}
	t.Skip("SKIP: the deployment has no Pack")
	return ""
}

func TestVolumes(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	var volumes []string
	for range 3 {
		volume, err := client.Volumes.Create(ctx, kibotos.CreateVolumeRequest{Name: t.Name(), SizeGib: 1, Labels: labels})
		lacking(t, "volumes", err)
		cleanup(t, func(ctx context.Context) error { _, err := client.Volumes.Delete(ctx, volume.ID); return err })
		volumes = append(volumes, volume.ID)
	}
	volume, err := client.Volumes.Wait(ctx, volumes[0])
	need(t, err)
	check(t, volume.Status == kibotos.VolumeStatusAvailable && volume.SizeGib == 1, "volume %+v", volume)
	got := ids(t, client.Volumes.Iter(ctx, kibotos.ListVolumesRequest{Labels: labels, Limit: 1}), func(v kibotos.Volume) string { return v.ID })
	for _, id := range volumes {
		check(t, slices.Contains(got, id), "%s is not in the list %v", id, got)
	}
	page, err := client.Volumes.List(ctx, kibotos.ListVolumesRequest{Labels: labels, Attached: kibotos.Ptr(false), Limit: 1})
	need(t, err)
	check(t, len(page.Data) == 1, "page %+v", page)
	for _, err := range client.Volumes.Pages(ctx, kibotos.ListVolumesRequest{Labels: labels}) {
		need(t, err)
	}

	volume, err = client.Volumes.Update(ctx, volumes[0], kibotos.UpdateVolumeRequest{Name: kibotos.Some("data"), Labels: map[string]*string{"x": kibotos.Ptr("y")}})
	need(t, err)
	check(t, volume.Name != nil && *volume.Name == "data" && volume.Labels["x"] == "y", "updated %+v", volume)
	_, err = client.Volumes.Resize(ctx, volumes[0], 2)
	need(t, err)
	volume, err = client.Volumes.Wait(ctx, volumes[0])
	need(t, err)
	check(t, volume.SizeGib == 2, "resized %+v", volume)
	_, err = client.Volumes.Resize(ctx, volumes[0], 1)
	check(t, err != nil, "a volume shrank")

	ws := newWorkspace(t, func(req *kibotos.CreateWorkspaceRequest) { req.Zone = volume.Zone })
	need(t, ws.Stop(ctx))
	need(t, ws.AttachVolume(ctx, kibotos.VolumeMount{ID: volumes[0], MountPath: "/data"}))
	need(t, ws.AttachVolume(ctx, kibotos.VolumeMount{ID: volumes[1], MountPath: "/other"}))
	need(t, ws.AttachVolume(ctx, kibotos.VolumeMount{ID: volumes[1], MountPath: "/more"}))
	mounts := func() map[string]string {
		need(t, ws.Refresh(ctx))
		mounts := map[string]string{}
		for _, v := range ws.Volumes {
			mounts[v.ID] = v.MountPath
		}
		return mounts
	}
	bound := mounts()
	check(t, maps.Equal(bound, map[string]string{volumes[0]: "/data", volumes[1]: "/more"}), "volumes %v", bound)
	volume, err = client.Volumes.Get(ctx, volumes[0])
	need(t, err)
	check(t, volume.WorkspaceID != nil && *volume.WorkspaceID == ws.ID, "bound volume %+v", volume)
	need(t, ws.DetachVolume(ctx, volumes[0]))
	bound = mounts()
	check(t, maps.Equal(bound, map[string]string{volumes[1]: "/more"}), "volumes %v", bound)
	err = ws.DetachVolume(ctx, volumes[0])
	check(t, err != nil && strings.Contains(err.Error(), "not attached"), "DetachVolume again = %v", err)
	need(t, ws.SetVolumes(ctx, []kibotos.VolumeMount{{ID: volumes[0], MountPath: "/data"}, {ID: volumes[1], MountPath: "/more"}}))
	check(t, len(ws.Volumes) == 2, "volumes %+v", ws.Volumes)
	need(t, ws.Start(ctx))
	volume, err = client.Volumes.Get(ctx, volumes[0])
	need(t, err)
	// A volume in use is recognized by its workspace. Its status may stay available.
	check(t, volume.WorkspaceID != nil && *volume.WorkspaceID == ws.ID &&
		(volume.Status == kibotos.VolumeStatusAvailable || volume.Status == kibotos.VolumeStatusAttached), "volume in use %+v", volume)
	need(t, ws.Files.As("root").WriteFile(ctx, "/data/file", []byte("x"), 0o644))
	_, err = client.Volumes.Delete(ctx, volumes[0])
	check(t, kibotos.HasCode(err, "volume_attached"), "deleting a volume in use: %v", err)
}
