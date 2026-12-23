package kibotos_test

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

func TestWorkspaceSessionsAndDirectories(t *testing.T) {
	const root = "/v1/workspaces/wks_1"
	const session = `{"id":"ses_1","workspace_id":"wks_1","endpoint":"https://ws.example","credential":"short-lived","generation":3,"scopes":["files:read","services:connect"],"expires_at":"2026-01-01T00:05:00Z","max_request_body_bytes":1048576}`
	check := func(got *kibotos.WorkspaceSession, err error) (any, error) {
		if err == nil && (got.Endpoint != "https://ws.example" || got.Credential != "short-lived" || got.Generation != 3 ||
			got.Scopes[1] != kibotos.WorkspaceSessionScopeServicesConnect || got.ExpiresAt.IsZero() || got.MaxRequestBodyBytes != 1<<20) {
			t.Errorf("unexpected session: %+v", got)
		}
		return got, err
	}
	runControlCases(t, []controlCase{
		{"first session", "POST", root + "/sessions", "", `{}`, session,
			func(ctx context.Context, c *kibotos.Client) (any, error) {
				return check(c.Workspaces.CreateSession(ctx, "wks_1", nil))
			}},
		{"renewed session", "POST", root + "/sessions", "",
			`{"expected_generation":3,"service_targets":[{"tcp_family":"ipv4","tcp_port":5432},{"unix_path":"/run/app.sock"}]}`, session,
			func(ctx context.Context, c *kibotos.Client) (any, error) {
				return check(c.Workspaces.CreateSession(ctx, "wks_1", &kibotos.CreateWorkspaceSessionParams{
					ExpectedGeneration: 3,
					ServiceTargets:     []kibotos.ServiceTarget{{TCPFamily: "ipv4", TCPPort: 5432}, {UnixPath: "/run/app.sock"}},
				}))
			}},
		{"create with directories", "POST", "/v1/workspaces", "", `{"template":{"id":"base"},"directories":["/var/lib/data"]}`,
			`{"directories":["/var/lib/data"],"directories_revision":1,"directory_observations":[{"path":"/old","mounted":false,"unmounted_reason":"removed","retains_data":true},{"path":"/var/lib/data","mounted":true,"retains_data":true}]}`,
			func(ctx context.Context, c *kibotos.Client) (any, error) {
				ws, err := c.Workspaces.Create(ctx, kibotos.CreateWorkspaceRequest{
					Template: kibotos.WorkspaceTemplateSpec{ID: "base"}, Directories: []string{"/var/lib/data"},
				})
				if err == nil && (ws.DirectoriesRevision != 1 || !reflect.DeepEqual(ws.Directories, []string{"/var/lib/data"}) ||
					*ws.DirectoryObservations[0].UnmountedReason != "removed" || ws.DirectoryObservations[1].UnmountedReason != nil) {
					t.Errorf("unexpected workspace: %+v", ws)
				}
				return ws, err
			}},
	})

	c := clientForHandler(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != root+"/directories" || !uuidV4Re.MatchString(r.Header.Get("Idempotency-Key")) {
			t.Errorf("unexpected request %s %s %v", r.Method, r.URL, r.Header)
		}
		checkJSONBody(t, r, `{"directories":[],"expected_directories_revision":2}`)
		io.WriteString(w, `{"id":"wks_1","directories":[],"directories_revision":3}`)
	})
	if ws, err := c.Workspaces.SetDirectories(context.Background(), "wks_1", nil, 2); err != nil || ws.DirectoriesRevision != 3 {
		t.Fatalf("workspace = %+v, err = %v", ws, err)
	}
	if _, err := c.Workspaces.CreateSession(context.Background(), "", nil); err == nil {
		t.Fatal("expected an error for an empty workspace id")
	}
}

func TestOrganizationPacks(t *testing.T) {
	const root = "/v1/packs/pck%2F1"
	const revision = `{"id":"r1","pack_id":"pck/1"}`
	digest := "sha256:" + strings.Repeat("1", 64)
	none := func(err error) (any, error) { return nil, err }
	runControlCases(t, []controlCase{
		{"create", "POST", "/v1/packs", "", `{"display_name":"Tools","description":"Build tools","repository":"org/tools","digest":"` + digest + `","tags":["stable"],"zone":"z"}`, revision,
			func(ctx context.Context, c *kibotos.Client) (any, error) {
				got, err := c.Packs.Create(ctx, kibotos.CreatePackRequest{DisplayName: "Tools", Description: "Build tools",
					Repository: "org/tools", Digest: digest, Tags: []string{"stable"}, Zone: "z"})
				if err == nil && got.PackID != "pck/1" {
					t.Errorf("unexpected revision: %+v", got)
				}
				return got, err
			}},
		{"create revision", "POST", root + "/revisions", "", `{"repository":"org/tools","digest":"` + digest + `"}`, revision,
			func(ctx context.Context, c *kibotos.Client) (any, error) {
				return c.Packs.CreateRevision(ctx, "pck/1", kibotos.CreatePackRevisionRequest{Repository: "org/tools", Digest: digest})
			}},
		{"set tag", "PUT", root + "/tags/beta%2F1", "", `{"revision":"r1","expected_revision":"r0"}`, `{"tag":"beta/1","revision":"r1"}`,
			func(ctx context.Context, c *kibotos.Client) (any, error) {
				return c.Packs.SetTag(ctx, "pck/1", "beta/1", kibotos.SetPackTagRequest{Revision: "r1", ExpectedRevision: "r0"})
			}},
		{"delete tag", "DELETE", root + "/tags/beta%2F1", "expected_revision=r1", "", "",
			func(ctx context.Context, c *kibotos.Client) (any, error) {
				return none(c.Packs.DeleteTag(ctx, "pck/1", "beta/1", "r1"))
			}},
		{"delete revision", "DELETE", root + "/revisions/r1", "", "", "",
			func(ctx context.Context, c *kibotos.Client) (any, error) {
				return none(c.Packs.DeleteRevision(ctx, "pck/1", "r1"))
			}},
		{"delete", "DELETE", root, "", "", "",
			func(ctx context.Context, c *kibotos.Client) (any, error) { return none(c.Packs.Delete(ctx, "pck/1")) }},
		{"owner", "GET", root, "", "", `{"id":"pck/1","owner":"organization"}`,
			func(ctx context.Context, c *kibotos.Client) (any, error) {
				got, err := c.Packs.Get(ctx, "pck/1")
				if err == nil && got.Owner != kibotos.PackOwnerOrganization {
					t.Errorf("unexpected owner: %+v", got)
				}
				return got, err
			}},
	})
}
