//go:build e2e

package e2e

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/rpc/kibotos/ctrl/v1"
)

func TestSessions(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), newWorkspace(t, nil)
	session, err := ws.OpenSession(ctx)
	need(t, err)
	out, err := session.Command("echo", "hello").Output(ctx)
	check(t, err == nil && string(out) == "hello\n", "echo = %q, %v", out, err)
	need(t, session.Files.WriteFile(ctx, "/tmp/shared", []byte("one workspace"), 0o600))
	data, err := ws.Files.ReadFile(ctx, "/tmp/shared")
	check(t, err == nil && string(data) == "one workspace", "ReadFile = %q, %v", data, err)

	credential, err := session.Credential(ctx)
	need(t, err)
	check(t, strings.HasPrefix(credential.Endpoint, "http") && credential.WorkspaceID == ws.ID && credential.Generation > 0 &&
		time.Until(credential.ExpiresAt) > 0 && credential.Scopes != nil && len(*credential.Scopes) > 0, "credential %+v", credential)
	text, err := json.Marshal(credential)
	need(t, err)
	check(t, credential.Credential != "" && !strings.Contains(string(text)+fmt.Sprintf("%v%+v%#v", credential, *credential, credential), credential.Credential), "the credential is printed")
	renewed, err := session.Renew(ctx)
	check(t, err == nil && renewed.ID != credential.ID && renewed.Generation == credential.Generation, "Renew = %+v, %v", renewed, err)
	own, err := ws.Session.Credential(ctx)
	check(t, err == nil && own.ID != renewed.ID && own.ID != credential.ID, "the session of the workspace has the credential %+v, %v", own, err)
	service, err := session.Credential(ctx, kibotos.ServiceTarget{TCPFamily: "ipv4", TCPPort: 8080})
	check(t, err == nil && service.ID != renewed.ID && service.Scopes != nil && len(*service.Scopes) > 0, "Credential for a service = %+v, %v", service, err)

	// An own request, and the generated clients.
	req, err := http.NewRequestWithContext(ctx, "GET", "/v1/files?"+url.Values{"path": {"/tmp/shared"}}.Encode(), nil)
	need(t, err)
	response, err := session.Do(req)
	need(t, err)
	defer response.Body.Close()
	data, err = io.ReadAll(response.Body)
	check(t, err == nil && response.StatusCode == 200 && string(data) == "one workspace", "Do = %s %q, %v", response.Status, data, err)
	list, err := session.RPC.Filesystem.ListDir(ctx, &ctrlv1.ListDirRequest{Path: "/tmp", Depth: 1})
	check(t, err == nil && len(list.GetEntries()) > 0, "ListDir = %v, %v", list, err)
	stream, err := session.RPC.Processes.Start(ctx, &ctrlv1.StartRequest{
		Argv: []string{"sh", "-c", "exit 3"}, Mode: &ctrlv1.StartRequest_Pipe{Pipe: &ctrlv1.ProcessPipeMode{}},
	})
	need(t, err)
	defer stream.Close()
	for {
		event, err := stream.Receive()
		need(t, err)
		if exited := event.GetExited(); exited != nil {
			check(t, exited.ExitCode == 3, "the exit code is %d", exited.ExitCode)
			break
		}
	}

	// An opened session ends with the run of the workspace, that of the
	// workspace goes on.
	need(t, ws.Stop(ctx))
	_, err = session.Command("true").Output(ctx)
	check(t, kibotos.IsInvalidState(err), "a command in a stopped workspace: %v", err)
	need(t, ws.Start(ctx))
	_, err = session.Command("true").Output(ctx)
	check(t, errors.Is(err, kibotos.ErrWorkspaceRestarted) && kibotos.HasCode(err, "workspace_restarted"), "a command after a restart: %v", err)
	need(t, ws.Command("true").Run(ctx))
	again, err := ws.OpenSession(ctx)
	need(t, err)
	need(t, again.Command("true").Run(ctx))
}

// Do reaches operations this SDK has no method for.
func TestClientDo(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), shared(t)
	var answer struct {
		ID     string         `json:"id"`
		Labels map[string]any `json:"labels"`
	}
	need(t, client.Do(ctx, "PATCH", "/v1/workspaces/"+ws.ID, map[string]any{"labels": map[string]string{"do": "1"}}, &answer))
	check(t, answer.ID == ws.ID && answer.Labels["do"] == "1", "Do = %+v", answer)
	err := client.Do(ctx, "GET", "/v1/workspaces/"+ws.ID+"0", nil, nil)
	check(t, kibotos.IsNotFound(err), "Do = %v", err)
}
