package kibotos_test

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"testing/fstest"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

var (
	ctx    = context.Background()
	client *kibotos.Client
	ws     *kibotos.Workspace
)

func Example() {
	client, err := kibotos.NewClientFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	ws, err := client.Workspaces.Create(ctx, kibotos.CreateWorkspaceRequest{
		Template:  kibotos.TemplateRef{ID: "kibotos-coding"},
		Resources: kibotos.Resources{Vcpus: 2, MemoryMib: 4096},
		Timeout:   kibotos.Timeout{Seconds: 3600, Action: kibotos.TimeoutActionStop},
	})
	if err != nil {
		log.Fatal(err)
	}
	defer ws.Delete(ctx)

	out, err := ws.Command("python3", "--version").Output(ctx)
	if err != nil {
		log.Print(err)
		return
	}
	fmt.Printf("%s", out)
}

func ExampleCommand() {
	script := []byte("import os; print(os.getcwd(), os.environ['MODE'])")
	if err := ws.Files.WriteFile(ctx, "project/train.py", script, 0o644); err != nil {
		log.Fatal(err)
	}
	cmd := ws.Command("python3", "-u", "train.py")
	cmd.Dir = "project" // relative to the home directory
	cmd.Env = map[string]string{"MODE": "test"}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr

	var exit *kibotos.ExitError
	if err := cmd.Run(ctx); errors.As(err, &exit) {
		fmt.Println("the command failed:", exit.ExitCode)
	} else if err != nil {
		log.Fatal(err)
	}
}

func ExampleCommand_Spawn() {
	process, err := ws.Command("python3", "-i").Spawn(ctx)
	if err != nil {
		log.Fatal(err)
	}
	if err := process.SendInput(ctx, []byte("print(6 * 7)\nexit()\n")); err != nil {
		log.Fatal(err)
	}
	for output, err := range process.Output(ctx) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%s: %s", output.Stream, output.Data)
	}
}

func ExampleFiles() {
	if err := ws.Files.WriteFile(ctx, "project/config.json", []byte("{}"), 0o644); err != nil {
		log.Fatal(err)
	}
	data, err := ws.Files.ReadFile(ctx, "project/config.json")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s", data)
}

func ExampleFiles_Upload() {
	file, err := os.Open("model.bin")
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()
	if err := ws.Files.Upload(ctx, "project/model.bin", file); err != nil {
		log.Fatal(err)
	}
}

func ExampleFiles_Watch() {
	for event, err := range ws.Files.Watch(ctx, "project") {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(event.Type, event.Path)
	}
}

func ExampleWorkspace_DialContext() {
	client := &http.Client{Transport: &http.Transport{DialContext: ws.DialContext}}
	response, err := client.Get("http://workspace:8080/")
	if err != nil {
		log.Fatal(err)
	}
	defer response.Body.Close()
	fmt.Println(response.Status)
}

func ExampleWorkspace_Wait() {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := ws.Wait(ctx, kibotos.WorkspaceStatusStopped); kibotos.IsWaitTimeout(err) {
		fmt.Println("still", ws.Status)
	}
}

// The two sessions do not depend on each other.
func ExampleWorkspace_OpenSession() {
	session, err := ws.OpenSession(ctx)
	if err != nil {
		log.Fatal(err)
	}
	err = session.Command("true").Run(ctx) // uses session
	if errors.Is(err, kibotos.ErrWorkspaceRestarted) {
		fmt.Println("open a new session")
	}
	err = ws.Command("true").Run(ctx) // uses ws.Session, which follows the workspace
	if err != nil {
		log.Fatal(err)
	}
}

func ExampleDesktop_Perform() {
	_, err := ws.Desktop.Perform(ctx,
		kibotos.MouseClick{At: &kibotos.Point{X: 320, Y: 180}},
		kibotos.TypeText{Text: "Hello"},
		kibotos.KeyPress{Keys: []string{"ctrl", "s"}},
	)
	if err != nil {
		log.Fatal(err)
	}
}

func ExampleTemplatesService_Build() {
	result, err := client.Templates.Build(ctx, kibotos.BuildRequest{
		Dir:         "./image",
		DisplayName: "Training",
		Description: "Python with our libraries",
		Log:         os.Stderr,
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result.ID, result.Revision)
}

func ExampleWorkspacesService_Iter() {
	for ws, err := range client.Workspaces.Iter(ctx, kibotos.ListWorkspacesRequest{
		Status: kibotos.WorkspaceStatusAvailable,
	}) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(ws.ID, ws.Zone)
	}
}

// A server that knows no workspace stands in for Kibotos here.
func ExampleIsNotFound() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error": {"code": "workspace_not_found", "message": "workspace not found", "request_id": "req_1"}}`)
	}))
	defer server.Close()
	client, err := kibotos.NewClient("kb_example", kibotos.WithBaseURL(server.URL))
	if err != nil {
		log.Fatal(err)
	}

	_, err = client.Workspaces.Get(ctx, "wks_1")
	fmt.Println(kibotos.IsNotFound(err))
	fmt.Println(err)
	// Output:
	// true
	// kibotos: 404 workspace_not_found: workspace not found (request_id=req_1)
}

// What is left out stays as it is, Some sets a value and Null removes it.
func ExampleNullable() {
	for _, update := range []kibotos.UpdateVolumeRequest{
		{Labels: map[string]*string{"team": kibotos.Ptr("ml"), "stage": nil}},
		{Name: kibotos.Some("datasets")},
		{Name: kibotos.Null[string]()},
	} {
		body, err := json.Marshal(update)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%s\n", body)
	}
	// Output:
	// {"labels":{"stage":null,"team":"ml"}}
	// {"name":"datasets"}
	// {"name":null}
}

func ExampleArchiveDir() {
	dir := fstest.MapFS{
		"Containerfile": {Data: []byte("FROM python:3.12\nCOPY . /app\n")},
		"main.py":       {Data: []byte("print('hello')\n")},
		"secret.env":    {Data: []byte("TOKEN=...\n")},
		".dockerignore": {Data: []byte("*.env\n")},
	}
	var archive bytes.Buffer
	if err := kibotos.ArchiveDir(ctx, &archive, dir, ""); err != nil {
		log.Fatal(err)
	}
	files := tar.NewReader(&archive)
	for {
		header, err := files.Next()
		if err == io.EOF {
			break
		} else if err != nil {
			log.Fatal(err)
		}
		fmt.Println(header.Name)
	}
	// Output:
	// .dockerignore
	// Containerfile
	// main.py
}
