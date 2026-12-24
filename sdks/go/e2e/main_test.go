//go:build e2e

// Package e2e runs every public method of the SDK against a deployment.
//
//	KIBOTOS_API_URL=... KIBOTOS_API_KEY=... go test -tags e2e ./e2e
//
// Everything it creates carries a label or a name of this run and is deleted
// at the end. What a deployment may lack is skipped with the reason. Set
//
//	KIBOTOS_E2E_TEMPLATE        the template of the workspaces, by default kibotos-coding
//	KIBOTOS_E2E_DESKTOP_PACK    a Pack with a desktop, by default one of the platform
//	KIBOTOS_E2E_TEMPLATE_IMAGE  a pushed image to register as a template, as repository@digest
//	KIBOTOS_E2E_PACK_IMAGE      the same for a Pack
//	KIBOTOS_CONTROL_URL         the control API of the conformance server, for the fault tests
package e2e

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

var (
	client     *kibotos.Client
	controlURL = strings.TrimSuffix(os.Getenv("KIBOTOS_CONTROL_URL"), "/")
	template   = cmp.Or(os.Getenv("KIBOTOS_E2E_TEMPLATE"), "kibotos-coding")
	run        = "sdk-go-e2e-" + randomHex(4)
	labels     = map[string]string{"e2e-run": run}
)

func randomHex(n int) string {
	out := make([]byte, n)
	rand.Read(out)
	return hex.EncodeToString(out)
}

func TestMain(m *testing.M) {
	var err error
	if client, err = kibotos.NewClientFromEnv(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Printf("run %s against %s\n", run, client.BaseURL())
	code := m.Run()
	if err := sweep(); err != nil {
		fmt.Fprintln(os.Stderr, "cleanup:", err)
		code = max(code, 1)
	}
	os.Exit(code)
}

// sweep deletes what is left of this run. Workspaces go first, because they
// hold the rest.
func sweep() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var errs []error
	found := func(kind, id string, err error) bool {
		if err != nil {
			errs = append(errs, fmt.Errorf("list %ss: %w", kind, err))
			return false
		}
		fmt.Println("cleanup:", kind, id)
		return true
	}
	remove := func(call func() error) { errs = append(errs, deleted(ctx, call)) }
	for ws, err := range client.Workspaces.Iter(ctx, kibotos.ListWorkspacesRequest{Labels: labels}) {
		if found("workspace", id(ws), err) && ws.Status != kibotos.WorkspaceStatusDeleting {
			remove(func() error { return ws.Delete(ctx) })
		}
	}
	for volume, err := range client.Volumes.Iter(ctx, kibotos.ListVolumesRequest{Labels: labels}) {
		if found("volume", volume.ID, err) && volume.Status != kibotos.VolumeStatusDeleting {
			remove(func() error { _, err := client.Volumes.Delete(ctx, volume.ID); return err })
		}
	}
	for egress, err := range client.Egresses.Iter(ctx, kibotos.ListEgressesRequest{Labels: labels}) {
		if found("egress", egress.ID, err) {
			remove(func() error { return client.Egresses.Delete(ctx, egress.ID) })
		}
	}
	for resolver, err := range client.Resolvers.Iter(ctx, kibotos.ListResolversRequest{Labels: labels}) {
		if found("resolver", resolver.ID, err) {
			remove(func() error { return client.Resolvers.Delete(ctx, resolver.ID) })
		}
	}
	return errors.Join(errs...)
}

func id(ws *kibotos.Workspace) string {
	if ws == nil {
		return ""
	}
	return ws.ID
}

// deleted deletes something and is patient while something else still uses it.
func deleted(ctx context.Context, call func() error) error {
	for {
		err := call()
		if err == nil || kibotos.IsNotFound(err) {
			return nil
		}
		// A volume stays attached until its workspace is really gone.
		if !kibotos.HasCode(err, "volume_attached") && !kibotos.IsResourceInUse(err) && !kibotos.IsInvalidState(err) && !kibotos.IsOperationInProgress(err) && !kibotos.IsConflict(err) {
			return err
		}
		select {
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
			return err
		}
	}
}

// cleanup deletes something at the end of the test, also after a failure.
func cleanup(t *testing.T, call func(context.Context) error) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := deleted(ctx, func() error { return call(ctx) }); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
}

func newWorkspace(t *testing.T, change func(*kibotos.CreateWorkspaceRequest)) *kibotos.Workspace {
	t.Helper()
	req := workspaceRequest(t.Name())
	if change != nil {
		change(&req)
	}
	ws, err := client.Workspaces.Create(t.Context(), req)
	if ws != nil {
		cleanup(t, func(ctx context.Context) error { return ws.Delete(ctx) })
	}
	need(t, err)
	return ws
}

func workspaceRequest(name string) kibotos.CreateWorkspaceRequest {
	return kibotos.CreateWorkspaceRequest{
		Name:      name,
		Labels:    labels,
		Template:  kibotos.TemplateRef{ID: template},
		Resources: kibotos.Resources{Vcpus: 1, MemoryMib: 1024},
		// If this program is killed, nothing stays for long.
		Timeout: kibotos.Timeout{Seconds: 1800, Action: kibotos.TimeoutActionDelete},
	}
}

var sharedWorkspace = sync.OnceValues(func() (*kibotos.Workspace, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return client.Workspaces.Create(ctx, workspaceRequest(run))
})

// shared returns a workspace for tests that do not change it.
func shared(t *testing.T) *kibotos.Workspace {
	t.Helper()
	ws, err := sharedWorkspace()
	need(t, err)
	return ws
}

// directory returns an own directory in the shared workspace.
func directory(t *testing.T, ws *kibotos.Workspace) string {
	t.Helper()
	dir := "/tmp/" + run + "-" + randomHex(4)
	need(t, ws.Files.MkdirAll(t.Context(), dir, 0o755))
	cleanup(t, func(ctx context.Context) error { return ws.Files.Remove(ctx, dir) })
	return dir
}

func need(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func check(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Errorf(format, args...)
	}
}

// lacking skips the test if the deployment does not have the feature at all.
func lacking(t *testing.T, feature string, err error) {
	t.Helper()
	var apiErr *kibotos.APIError
	if errors.As(err, &apiErr) && (apiErr.Status == http.StatusNotImplemented || kibotos.IsCapabilityUnavailable(err)) {
		t.Skipf("SKIP: the deployment has no %s: %v", feature, err)
	}
	need(t, err)
}

// image returns the image to register, as repository and digest.
func image(t *testing.T, variable string) (repository, digest string) {
	t.Helper()
	value := os.Getenv(variable)
	if value == "" && controlURL != "" {
		value = "org-conformance/image@sha256:" + strings.Repeat("1", 64)
	}
	repository, digest, ok := strings.Cut(value, "@")
	if !ok {
		t.Skipf("SKIP: no image to register, set %s to repository@digest", variable)
	}
	return repository, digest
}

// eventually repeats a check until it succeeds.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen in time", what)
		}
	}
}

func ids[T any](t *testing.T, list func(func(T, error) bool), id func(T) string) []string {
	t.Helper()
	var out []string
	for item, err := range list {
		need(t, err)
		check(t, !slices.Contains(out, id(item)), "%s is in the list twice", id(item))
		out = append(out, id(item))
	}
	return out
}
