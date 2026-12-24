//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

const base = "docker.io/library/python:3.12-slim"

func TestTemplateBuild(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	for name, content := range map[string]string{
		"Containerfile": "FROM " + base + "\nARG GREETING\nRUN echo \"$GREETING\"\nRUN useradd -m app\nUSER app\n",
		".dockerignore": "ignored\n",
		"ignored":       "x",
	} {
		need(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	var log bytes.Buffer
	var created *kibotos.Build
	result, err := client.Templates.Build(ctx, kibotos.BuildRequest{
		Dir: dir, DisplayName: run, Description: "Built by a test", Args: map[string]string{"GREETING": "hello from the build"},
		Log: &log, OnCreate: func(build *kibotos.Build) { created = build },
	})
	lacking(t, "online builds", err)
	cleanup(t, func(ctx context.Context) error { return deleteTemplate(ctx, result.ID) })
	check(t, strings.Contains(log.String(), "hello from the build"), "log %q", &log)
	check(t, len(result.BaseImages) == 1 && result.Revision != "", "result %+v", result)

	build, err := client.Builds.Get(ctx, created.ID)
	need(t, err)
	check(t, build.Status == kibotos.BuildStatusSucceeded && build.Result.ID == result.ID, "build %+v", build)
	got := ids(t, client.Builds.Iter(ctx, kibotos.ListBuildsRequest{Kind: kibotos.BuildKindTemplate, Status: kibotos.BuildStatusSucceeded}), func(b kibotos.Build) string { return b.ID })
	check(t, slices.Contains(got, created.ID), "builds %v", got)
	page, err := client.Builds.List(ctx, kibotos.ListBuildsRequest{Limit: 1, Zone: build.Zone})
	check(t, err == nil && len(page.Data) == 1, "page %+v, %v", page, err)
	logs, err := client.Builds.Logs(ctx, created.ID, kibotos.BuildLogsRequest{Offset: 5, Wait: time.Second})
	check(t, err == nil && strings.HasPrefix(log.String()[5:], logs.Data), "logs %+v, %v", logs, err)
}

func TestPackBuildSteps(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	build, err := client.Builds.Create(ctx, kibotos.CreateBuildRequest{
		Kind: kibotos.BuildKindPack, DisplayName: run, Description: "Built by a test",
		Source: kibotos.CreateBuildSource{Type: kibotos.BuildSourceTypeArchive, Containerfile: "deploy/Containerfile"},
	})
	lacking(t, "online builds", err)
	cleanup(t, func(ctx context.Context) error {
		if _, err := client.Builds.Cancel(ctx, build.ID); kibotos.IsConflict(err) || kibotos.IsInvalidState(err) {
			return nil // it has ended
		} else {
			return err
		}
	})
	files := fstest.MapFS{
		"deploy/Containerfile": {Data: []byte("FROM " + base + "\nRUN echo building\nRUN --mount=type=secret,id=token cat /run/secrets/token && echo\n")},
		"noise":                {Data: make([]byte, 3<<20)}, // more than one request takes
	}
	var archive bytes.Buffer
	need(t, kibotos.ArchiveDir(ctx, &archive, files, "deploy/Containerfile"))
	need(t, client.Builds.Upload(ctx, build.ID, bytes.NewReader(archive.Bytes())))
	build, err = client.Builds.Start(ctx, build.ID, kibotos.StartBuildRequest{Secrets: map[string]string{"token": "hunter22"}})
	need(t, err)
	check(t, build.StartedAt != nil, "started %+v", build)
	var log strings.Builder
	need(t, client.Builds.FollowLogs(ctx, build.ID, &log))
	check(t, strings.Contains(log.String(), "building\n") && strings.Contains(log.String(), "********\n") && !strings.Contains(log.String(), "hunter22"), "log %q", &log)
	// The image lacks the labels of a Pack.
	build, err = client.Builds.Wait(ctx, build.ID, kibotos.BuildStatusFailed)
	need(t, err)
	check(t, build.Failure != nil && build.Failure.Code == kibotos.BuildFailureCodeImageInvalid, "failure %+v", build.Failure)
}

func TestPackBuild(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	result, err := client.Packs.Build(ctx, kibotos.BuildRequest{
		FS: fstest.MapFS{
			"Containerfile": {Data: []byte("FROM scratch\nLABEL app.kibotos.pack.schema=v1\nLABEL app.kibotos.pack.mount=hello\nCOPY hello /bin/hello\n")},
			"hello":         {Data: []byte("#!/bin/sh\necho hello\n"), Mode: 0o755},
		},
		DisplayName: run, Description: "Built by a test",
	})
	lacking(t, "online builds", err)
	need(t, deletePack(ctx, result.ID, []string{result.Revision}))
}

func TestBuildFails(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, err := client.Templates.Build(ctx, kibotos.BuildRequest{
		FS: fstest.MapFS{"Dockerfile": {Data: []byte("FROM " + base + "\nRUN false\n")}}, DisplayName: run, Description: "Fails",
	})
	var failed *kibotos.BuildError
	if !errors.As(err, &failed) {
		lacking(t, "online builds", err)
	}
	check(t, failed != nil && failed.Build.Failure != nil && failed.Build.Failure.Code == kibotos.BuildFailureCodeBuildFailed && strings.Contains(err.Error(), failed.Build.ID), "Build = %v", err)
}

// The next build of the server fails, whoever creates it, so this runs alone.
func TestFaultBuildPreparation(t *testing.T) {
	control(t, "POST", "/builds/fail", map[string]any{"code": "capacity_unavailable", "message": "the zone is full", "retryable": true}, nil)
	var created *kibotos.Build
	_, err := client.Templates.Build(t.Context(), kibotos.BuildRequest{
		FS: fstest.MapFS{"Containerfile": {Data: []byte("FROM " + base + "\n")}}, DisplayName: run, Description: "Fails before the upload",
		OnCreate: func(build *kibotos.Build) { created = build },
	})
	var failed *kibotos.BuildError
	if !errors.As(err, &failed) || failed.Build.Failure == nil {
		t.Fatalf("Build = %v", err)
	}
	failure := failed.Build.Failure
	check(t, failure.Code == kibotos.BuildFailureCodeCapacityUnavailable && failure.Retryable && failed.Build.ID == created.ID &&
		strings.Contains(err.Error(), "capacity_unavailable: the zone is full"), "Build = %v", err)
}

func TestBuildCancel(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	build, err := client.Builds.Create(ctx, kibotos.CreateBuildRequest{
		Kind: kibotos.BuildKindTemplate, DisplayName: run, Description: "Canceled by a test",
		Source: kibotos.CreateBuildSource{Type: kibotos.BuildSourceTypeArchive},
	})
	lacking(t, "online builds", err)
	build, err = client.Builds.Cancel(ctx, build.ID)
	check(t, err == nil && build.Status == kibotos.BuildStatusCanceled, "Cancel = %+v, %v", build, err)
	_, err = client.Builds.Wait(ctx, build.ID)
	check(t, kibotos.IsUnexpectedStatus(err), "waiting for a canceled build: %v", err)
	last, ok := kibotos.ResourceFromError(err)
	check(t, ok && last.Build != nil && last.Build.Status == kibotos.BuildStatusCanceled, "last state %+v", last)
}

func TestImageBuild(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	result, err := client.Templates.Build(ctx, kibotos.BuildRequest{Image: base, AddUser: true, DisplayName: run, Description: "Converted by a test"})
	lacking(t, "online builds", err)
	cleanup(t, func(ctx context.Context) error { return deleteTemplate(ctx, result.ID) })
	template, err := client.Templates.Get(ctx, result.ID)
	check(t, err == nil && template.Owner == kibotos.CatalogOwnerOrganization, "template %+v, %v", template, err)
}
