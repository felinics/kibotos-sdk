package harness

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

// TestEveryOperation reaches every operation of the four contracts once. Any
// answer that breaks a contract fails the test when it ends.
func TestEveryOperation(t *testing.T) {
	c := start(t)
	get := func(path string) { t.Helper(); call[any](c, http.StatusOK, "GET", path, nil) }
	remove := func(status int, path string) { t.Helper(); call[any](c, status, "DELETE", path, nil) }

	get("/openapi.json")
	c.send(http.StatusOK, "GET", c.APIURL+"/openapi.yaml", "", nil, nil)
	get("/zones")
	call[v1.RegistryCredential](c, http.StatusCreated, "POST", "/registry/credentials", object{"repository": "app"})

	// Templates and Packs share their shape.
	digest := "sha256:" + strings.Repeat("ab", 32)
	image := object{"display_name": "App", "description": "Runs the app", "repository": "app", "digest": digest}
	next := object{"repository": "app", "digest": digest}
	template := call[v1.TemplateWithRevision](c, http.StatusCreated, "POST", "/templates", image)
	pack := call[v1.PackRevision](c, http.StatusCreated, "POST", "/packs", image)
	for path, first := range map[string]string{"/templates/" + template.ID: template.Revision.ID, "/packs/" + pack.PackID: pack.ID} {
		get(path[:strings.LastIndex(path, "/")])
		get(path)
		get(path + "/revisions/" + first)
		second := call[object](c, http.StatusCreated, "POST", path+"/revisions", next)["id"].(string)
		call[any](c, http.StatusOK, "PUT", path+"/tags/beta", object{"revision": second, "expect_absent": true})
		remove(http.StatusNoContent, path+"/tags/beta?expected_revision="+second)
		remove(http.StatusNoContent, path+"/tags/latest?expected_revision="+first)
		remove(http.StatusNoContent, path+"/revisions/"+second)
		remove(http.StatusNoContent, path+"/revisions/"+first)
	}
	get("/templates/kibotos-minimal/revisions")
	remove(http.StatusNoContent, "/templates/"+template.ID)
	remove(http.StatusNoContent, "/packs/"+pack.PackID)

	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	egress := call[v1.Egress](c, http.StatusCreated, "POST", "/egresses", object{"protocol": "wireguard", "wireguard": object{
		"private_key": key, "peer_public_key": key, "endpoint": "vpn.example.com:51820", "addresses": []string{"10.0.0.2"},
	}})
	resolver := call[v1.Resolver](c, http.StatusCreated, "POST", "/resolvers", object{"protocol": "udp", "udp": object{"address": "9.9.9.9:53"}})
	get("/egresses")
	get("/resolvers")
	get("/egresses/" + egress.ID)
	get("/resolvers/" + resolver.ID)
	call[any](c, http.StatusOK, "PATCH", "/egresses/"+egress.ID, object{"name": "exit"})
	call[any](c, http.StatusOK, "PATCH", "/resolvers/"+resolver.ID, object{"labels": object{"a": "b"}})
	call[any](c, http.StatusOK, "PUT", "/egresses/"+egress.ID, object{"protocol": "socks5", "socks5": object{"address": "proxy.example.com:1080"}})
	call[any](c, http.StatusOK, "PUT", "/resolvers/"+resolver.ID, object{"protocol": "tls", "tls": object{"address": "9.9.9.9:853"}})

	volume := call[v1.Volume](c, http.StatusAccepted, "POST", "/volumes", object{"size_gib": 1})
	get("/volumes/" + volume.ID + "/wait?status=available")
	get("/volumes/" + volume.ID)
	get("/volumes")
	call[any](c, http.StatusOK, "PATCH", "/volumes/"+volume.ID, object{"name": "data"})
	call[any](c, http.StatusAccepted, "POST", "/volumes/"+volume.ID+"/resize", object{"size_gib": 2})
	get("/volumes/" + volume.ID + "/wait?status=available")

	w := c.workspace(object{"packs": []any{"kibotos-desktop-env", object{"id": "code-editor", "tag": "stable"}}, "timeout": object{"seconds": 600}})
	path := "/workspaces/" + w.ID
	get("/workspaces")
	get(path)
	get(path + "/metrics")
	call[any](c, http.StatusOK, "PATCH", path, object{"name": "renamed", "labels": object{"team": "a"}})
	call[any](c, http.StatusOK, "POST", path+"/timeout", object{"seconds": 0})
	call[any](c, http.StatusOK, "PUT", path+"/directories", object{"directories": []string{"/srv"}, "expected_directories_revision": w.DirectoriesRevision})
	call[any](c, http.StatusOK, "PUT", path+"/packs", object{"packs": []any{"kibotos-desktop-env"}})
	call[any](c, http.StatusAccepted, "PUT", path+"/network", object{
		"mode": "public_internet", "egresses": []any{object{"egress_id": egress.ID, "destinations": []string{"0.0.0.0/0"}}},
		"resolvers": []any{object{"resolver_id": resolver.ID, "path": object{"type": "egress", "egress_id": egress.ID}}},
	})
	exposure := call[v1.Exposure](c, http.StatusCreated, "POST", path+"/exposures", object{"port": 8080})
	get(path + "/exposures")
	get(path + "/exposures/" + exposure.ID)
	remove(http.StatusOK, path+"/exposures/"+exposure.ID)

	c.dataPlane(w.ID)

	call[any](c, http.StatusAccepted, "POST", path+"/stop", nil)
	get(path + "/wait?status=stopped")
	call[any](c, http.StatusOK, "PUT", path+"/volume", object{"id": volume.ID})
	call[any](c, http.StatusOK, "DELETE", path+"/volume", nil)
	call[any](c, http.StatusOK, "PUT", path+"/volumes", object{"volumes": []any{object{"id": volume.ID, "mount_path": "/data"}}})
	call[any](c, http.StatusAccepted, "POST", path+"/start", nil)
	get(path + "/wait?status=available")
	remove(http.StatusAccepted, path)
	eventually(t, "the deletion of the workspace", func() bool {
		return call[v1.WorkspacePage](c, http.StatusOK, "GET", "/workspaces", nil).Data == nil || len(call[v1.WorkspacePage](c, http.StatusOK, "GET", "/workspaces", nil).Data) == 0
	})
	remove(http.StatusAccepted, "/volumes/"+volume.ID)
	remove(http.StatusNoContent, "/egresses/"+egress.ID)
	remove(http.StatusNoContent, "/resolvers/"+resolver.ID)

	build := c.build(object{"kind": "template", "display_name": "App", "description": "Runs the app"}, "FROM debian:13\nUSER app\n")
	get("/builds")
	get("/builds/" + build.ID + "/logs")
	canceled := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", object{
		"kind": "pack", "display_name": "Tools", "description": "Some tools", "source": object{"type": "archive"},
	})
	call[any](c, http.StatusOK, "POST", "/builds/"+canceled.ID+"/cancel", nil)

	if uncovered := c.report().Uncovered; len(uncovered) > 0 {
		t.Errorf("not covered: %s", strings.Join(uncovered, ", "))
	}
}

// dataPlane reaches every operation of the data plane contracts.
func (c *client) dataPlane(workspaceID string) {
	t := c.t
	t.Helper()
	ctx := context10(t)
	session := c.session(workspaceID, object{"tcp_family": "ipv4", "tcp_port": 9000})
	file := session.Endpoint + "/v1/files?path=notes.txt"
	c.send(http.StatusOK, "PUT", file, session.Credential, nil, strings.NewReader("hello"))
	c.send(http.StatusOK, "GET", file, session.Credential, nil, nil)
	upload := func(fields ...string) http.Header {
		header := http.Header{"Upload-Draft-Interop-Version": {"11"}}
		for i := 0; i < len(fields); i += 2 {
			header.Set(fields[i], fields[i+1])
		}
		return header
	}
	created := c.send(http.StatusCreated, "POST", file, session.Credential, upload("Upload-Complete", "?0"), nil)
	location := session.Endpoint + created.Header.Get("Location")
	c.send(http.StatusNoContent, "PATCH", location, session.Credential, upload("Upload-Complete", "?0", "Upload-Offset", "0", "Content-Type", "application/partial-upload"), strings.NewReader("part"))
	c.send(http.StatusNoContent, "HEAD", location, session.Credential, upload(), nil)
	c.send(http.StatusNoContent, "DELETE", location, session.Credential, upload(), nil)

	rpc := connectTo(session)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := rpc.MakeDir(ctx, &ctrlv1.MakeDirRequest{Path: "dir"})
	must(err)
	_, err = rpc.Move(ctx, &ctrlv1.MoveRequest{Source: "notes.txt", Destination: "dir/notes.txt"})
	must(err)
	_, err = rpc.Stat(ctx, &ctrlv1.StatRequest{Path: "dir/notes.txt"})
	must(err)
	_, err = rpc.ListDir(ctx, &ctrlv1.ListDirRequest{Path: ".", Depth: 2})
	must(err)
	_, err = rpc.Remove(ctx, &ctrlv1.RemoveRequest{Path: "dir"})
	must(err)
	watch, err := rpc.WatchDir(ctx, &ctrlv1.WatchDirRequest{Path: "."})
	must(err)
	_, err = watch.Receive()
	must(err)
	must(watch.Close())

	_, err = rpc.Screenshot(ctx, &ctrlv1.ScreenshotRequest{})
	must(err)
	_, err = rpc.PerformActions(ctx, &ctrlv1.PerformActionsRequest{Actions: []*ctrlv1.DesktopAction{{Action: &ctrlv1.DesktopAction_PressKeys{PressKeys: &ctrlv1.PressKeys{Keys: []string{"ctrl", "c"}}}}}})
	must(err)

	pipe, err := rpc.Start(ctx, &ctrlv1.StartRequest{Argv: []string{"cat"}, Mode: &ctrlv1.StartRequest_Pipe{Pipe: &ctrlv1.ProcessPipeMode{Stdin: true}}})
	must(err)
	event, err := pipe.Receive()
	must(err)
	id := event.GetAttached().GetExecId()
	_, err = rpc.Lookup(ctx, &ctrlv1.LookupRequest{Pid: event.GetAttached().GetPid()})
	must(err)
	_, err = rpc.SendInput(ctx, &ctrlv1.SendInputRequest{ExecId: id, Data: []byte("x")})
	must(err)
	_, err = rpc.CloseStdin(ctx, &ctrlv1.CloseStdinRequest{ExecId: id})
	must(err)
	pty, err := rpc.Start(ctx, &ctrlv1.StartRequest{Argv: []string{"sleep", "60"}, Mode: &ctrlv1.StartRequest_Pty{Pty: &ctrlv1.ProcessPtyMode{Rows: 24, Columns: 80}}})
	must(err)
	event, err = pty.Receive()
	must(err)
	id = event.GetAttached().GetExecId()
	_, err = rpc.Resize(ctx, &ctrlv1.ResizeRequest{ExecId: id, Rows: 30, Columns: 100})
	must(err)
	attached, err := rpc.Attach(ctx, &ctrlv1.AttachRequest{ExecId: id})
	must(err)
	_, err = attached.Receive()
	must(err)
	_, err = rpc.SendSignal(ctx, &ctrlv1.SendSignalRequest{ExecId: id, Signal: ctrlv1.ProcessSignal_PROCESS_SIGNAL_SIGKILL})
	must(err)

	socket := c.dial(session, "tcp_family=ipv4&tcp_port=9000")
	must(socket.Write(ctx, websocket.MessageBinary, []byte("\x00hi")))
	must(socket.Write(ctx, websocket.MessageBinary, []byte{1}))
	for {
		if _, _, err := socket.Read(ctx); err != nil {
			if websocket.CloseStatus(err) != websocket.StatusNormalClosure {
				t.Errorf("the service connection ended with %v", err)
			}
			return
		}
	}
}
