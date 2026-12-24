# Kibotos Go SDK

The official Go SDK for [Kibotos](https://docs.kibo.to). It needs Go 1.26 or later.

```bash
go get github.com/felinics/kibotos-sdk/sdks/go
```

```go
package main

import (
	"context"
	"fmt"
	"log"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

func main() {
	ctx := context.Background()

	// Reads KIBOTOS_API_KEY.
	client, err := kibotos.NewClientFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	ws, err := client.Workspaces.Create(ctx, kibotos.CreateWorkspaceRequest{
		Template: kibotos.TemplateRef{ID: "kibotos-coding"},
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
```

It looks like the standard library where it can:

```go
// Files, like os. A relative path starts at the home directory.
err := ws.Files.WriteFile(ctx, "project/train.py", data, 0o644)
data, err = ws.Files.ReadFile(ctx, "project/train.py")

// Commands, like os/exec
cmd := ws.Command("python3", "-u", "train.py")
cmd.Dir = "project"
cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
err = cmd.Run(ctx)

// Connections, as a net.Conn
conn, err := ws.DialContext(ctx, "tcp", "127.0.0.1:5432")
web := &http.Client{Transport: &http.Transport{DialContext: ws.DialContext}}

// Lists, as iterators
for volume, err := range client.Volumes.Iter(ctx, kibotos.ListVolumesRequest{}) {
	if err != nil {
		return err
	}
	fmt.Println(volume.ID)
}

// The desktop
err = ws.Desktop.Click(ctx, 320, 180)

// A session of its own. ws.Command and the like always use ws.Session.
session, err := ws.OpenSession(ctx)
out, err := session.Command("hostname").Output(ctx)
credential, err := session.Credential(ctx) // renewed when it is due

// Your own templates, built on Kibotos (not available on the platform yet)
result, err := client.Templates.Build(ctx, kibotos.BuildRequest{
	Dir: "./image", DisplayName: "Training", Description: "Python with our libraries", Log: os.Stderr,
})
```

`NewClientFromEnv` reads the address of the API from `KIBOTOS_API_URL`, and `WithBaseURL` sets it in the program. The default is `https://api.kibo.to/v1`.

## Documentation

- [Guide](https://docs.kibo.to/en/docs/sdk/go), also in [docs](./docs)
- [Reference](https://pkg.go.dev/github.com/felinics/kibotos-sdk/sdks/go)
- [Example](../../examples/go)
- [Changelog](./CHANGELOG.md), with a table for the way from 0.2 to 0.3

## Development

The types and clients in `internal/gen` and `rpc` are generated from the [contracts](../../contracts). See [codegen](../../codegen/README.md).

```bash
mise x -- go test -race ./...  # unit tests
./e2e/conformance.sh           # all public methods against the conformance server
```

The end-to-end suite also runs against a real deployment. It creates workspaces and other resources there and deletes them in the end:

```bash
KIBOTOS_API_URL=... KIBOTOS_API_KEY=... go test -tags e2e -v ./e2e
```

What the deployment lacks is skipped, and the output says why.
