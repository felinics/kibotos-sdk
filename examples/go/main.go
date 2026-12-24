// This example creates a workspace, runs commands in it, talks to a web server
// inside it and deletes it again.
//
//	KIBOTOS_API_KEY=kb_... go run .
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

const page = "<h1>Hello from a workspace</h1>\n"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) (err error) {
	client, err := kibotos.NewClientFromEnv()
	if err != nil {
		return err
	}

	fmt.Println("Creating a workspace ...")
	ws, err := client.Workspaces.Create(ctx, kibotos.CreateWorkspaceRequest{
		Name:      "go-sdk-example",
		Template:  kibotos.TemplateRef{ID: "kibotos-coding"},
		Resources: kibotos.Resources{Vcpus: 2, MemoryMib: 2048},
		// Even if this program dies, nothing stays behind.
		Timeout: kibotos.Timeout{Seconds: 900, Action: kibotos.TimeoutActionDelete},
		Labels:  map[string]string{"example": "go-sdk"},
	})
	if ws != nil {
		defer func() {
			// Also after Ctrl+C, when ctx has ended.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			err = errors.Join(err, ws.Delete(ctx))
		}()
	}
	if err != nil {
		return err
	}
	fmt.Printf("%s is %s in zone %s\n", ws.ID, ws.Status, ws.Zone)

	// Run a command.
	out, err := ws.Command("python3", "--version").Output(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("%s", out)

	// Write a file and serve it. Paths are relative to the home directory.
	if err := ws.Files.WriteFile(ctx, "site/index.html", []byte(page), 0o644); err != nil {
		return err
	}
	server := ws.Command("python3", "-m", "http.server", "8000", "--bind", "127.0.0.1")
	server.Dir = "site"
	if err := server.Start(ctx); err != nil {
		return err
	}

	// Talk to it from here. No public address is needed.
	body, err := get(ctx, ws, "http://workspace:8000/")
	if err != nil {
		return err
	}
	fmt.Print(body)

	// Stop it. A process that a signal ended is an ExitError.
	if err := server.Process.Signal(ctx, kibotos.SIGTERM); err != nil {
		return err
	}
	var exit *kibotos.ExitError
	if err := server.Wait(ctx); err != nil && !errors.As(err, &exit) {
		return err
	}
	fmt.Println("The server has ended:", server.State)
	return nil
}

// get loads a page from a server in the workspace. The server needs a moment
// to start, so get tries for a while.
func get(ctx context.Context, ws *kibotos.Workspace, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{DialContext: ws.DialContext}}
	defer client.CloseIdleConnections()
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return "", err
		}
		response, err := client.Do(request)
		if err == nil {
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			return string(body), err
		}
		select {
		case <-ctx.Done():
			return "", err
		case <-time.After(200 * time.Millisecond):
		}
	}
}
