//go:build e2e

package e2e

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// base is the image the builds start from.
const base = "docker.io/library/python:3.12-slim"

func TestCatalog(t *testing.T) {
	t.Parallel()
	zones := asJSON(t, "zone", "list").list("data")
	check(t, len(zones) > 0 && strings.Contains(kibo(t, "zone", "list"), fmt.Sprint(zones[0]["id"])), "zones %v", zones)

	check(t, contains(t, template, "template", "list"), "%s is not in the list, set KIBOTOS_E2E_TEMPLATE", template)
	got := asJSON(t, "template", "get", template)
	revision := fmt.Sprint(got["default_revision"])
	check(t, contains(t, revision, "template", "revision", "list", template), "%s is not in the list", revision)
	kibo(t, "template", "revision", "get", template, revision)
	check(t, asJSON(t, "template", "revision", "get", template, revision)["template_id"] == template, "the revision has another template")
	fails(t, 1, "template_not_found", "template", "get", run)

	packs := asJSON(t, "pack", "list").list("data")
	if len(packs) == 0 {
		skip(t, "the deployment has no Packs", "pack get", "pack revision get")
	}
	pack := fmt.Sprint(packs[0]["id"])
	got = asJSON(t, "pack", "get", pack)
	check(t, got["id"] == pack, "got %v", got)
	kibo(t, "pack", "get", pack)
	kibo(t, "pack", "revision", "get", pack, fmt.Sprint(got["default_revision"]))
	fails(t, 1, "pack_not_found", "pack", "get", run)
}

func TestRegistryCredential(t *testing.T) {
	t.Parallel()
	r := call{args: []string{"registry", "credential", "e2e/" + run, "--lifetime", "5m", "--json"}}.try(t)
	unavailable(t, r, "registry", "registry credential")
	got := parse(t, nil, r.stdout)
	check(t, got["repository"] == "e2e/"+run && got["registry"] != "" && got["username"] != "" && got["password"] != "", "the credential lacks a field")
	covered([]string{"registry", "credential"})
	fails(t, 2, "invalid_usage", "registry", "credential")
}

// unavailable skips a test when the deployment does not have the feature.
func unavailable(t *testing.T, r result, feature string, commands ...string) {
	t.Helper()
	if r.code == 0 {
		return
	}
	if strings.Contains(r.stderr, `"capability_unavailable"`) || strings.Contains(r.stderr, `"status": 501`) {
		skip(t, "the deployment has no "+feature, commands...)
	}
	t.Fatalf("%s: exit status %d\n%s%s", feature, r.code, r.stdout, r.stderr)
}

// packRevisions has the revisions of each Pack that may have lost their tags:
// there is no list of the revisions of a Pack.
var packRevisions sync.Map

// deleteCatalogItem deletes a template or Pack with its tags and revisions.
func deleteCatalogItem(kind, id string) error {
	var errs []error
	read := func(args ...string) object {
		r, err := call{args: append(args, "--json")}.run()
		if err != nil || r.code != 0 {
			return nil
		}
		return parseQuietly(r.stdout)
	}
	item := read(kind, "get", id)
	tags, _ := item["tags"].(map[string]any)
	var revisions []string
	for tag, revision := range tags {
		revisions = append(revisions, fmt.Sprint(revision))
		errs = append(errs, remove(kind, "tag", "delete", id, tag, "--expected-revision", fmt.Sprint(revision)))
	}
	if kind == "template" {
		for _, revision := range read(kind, "revision", "list", id).list("data") {
			revisions = append(revisions, fmt.Sprint(revision["id"]))
		}
	} else if known, ok := packRevisions.Load(id); ok {
		revisions = append(revisions, known.([]string)...)
	}
	slices.Sort(revisions)
	for _, revision := range slices.Compact(revisions) {
		errs = append(errs, remove(kind, "revision", "delete", id, revision))
	}
	return errors.Join(append(errs, remove(kind, "delete", id))...)
}

// TestRegister registers an image twice, moves tags and deletes everything.
func TestRegister(t *testing.T) {
	t.Parallel()
	for kind, variable := range map[string]string{"template": "KIBOTOS_E2E_TEMPLATE_IMAGE", "pack": "KIBOTOS_E2E_PACK_IMAGE"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			image := os.Getenv(variable)
			if image == "" && controlURL != "" {
				image = "org-conformance/image@sha256:" + strings.Repeat("1", 64)
			}
			if image == "" {
				skip(t, "there is no pushed image to register, set "+variable+" to repository@digest", kind+" register", kind+" revision register")
			}
			name := run + "-" + kind
			created := asJSON(t, kind, "register", "--image", image, "--display-name", name, "--description", "Registered by a test", "--tag", "stable")
			item := fmt.Sprint(created["id"])
			if kind == "pack" { // the answer is the revision
				item = fmt.Sprint(created["pack_id"])
			}
			t.Cleanup(func() {
				if err := deleteCatalogItem(kind, item); err != nil {
					t.Errorf("cleanup: %v", err)
				}
			})
			first := fmt.Sprint(asJSON(t, kind, "get", item).at("tags", "stable"))
			check(t, contains(t, item, kind, "list"), "%s is not in the list", item)
			second := id(t, kind, "revision", "register", item, "--image", image)
			check(t, second != first, "the second revision is %s again", second)
			tags(t, kind, item, first, second)
		})
	}
}

// tags moves and deletes a tag, and deletes the second revision and the item.
func tags(t *testing.T, kind, item, first, second string) {
	t.Helper()
	if kind == "pack" {
		packRevisions.Store(item, []string{first, second})
	}
	at := func(tag string) any { return asJSON(t, kind, "get", item).at("tags", tag) }
	kibo(t, kind, "tag", "set", item, "e2e", first, "--expect-absent")
	check(t, at("e2e") == first, "the tag is at %v", at("e2e"))
	fails(t, 1, "conflict", kind, "tag", "set", item, "e2e", second, "--expected-revision", second)
	kibo(t, kind, "tag", "set", item, "e2e", second, "--expected-revision", first)
	check(t, at("e2e") == second, "the tag is at %v", at("e2e"))
	inUse := map[string]string{"template": "resource_in_use", "pack": "invalid_state"}[kind]
	failure := fails(t, 1, inUse, kind, "revision", "delete", item, second, "--yes")
	check(t, strings.Contains(fmt.Sprint(failure["hint"]), "kibo "+kind+" tag"), "hint %v", failure["hint"])
	kibo(t, kind, "tag", "delete", item, "e2e", "--expected-revision", second, "--yes")
	check(t, at("e2e") == nil, "the tag is still at %v", at("e2e"))
	need(t, deleteCatalogItem(kind, item))
	fails(t, 1, kind+"_not_found", kind, "get", item)
}

var buildID = regexp.MustCompile(`bld_[0-9a-z]+`)

func source(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir+"/Containerfile", "FROM "+base+"\nARG GREETING\nRUN echo \"$GREETING\"\nCOPY app /app\nRUN useradd -m app || true\nUSER app\n")
	write(t, dir+"/app/main.py", "print('hello')\n")
	write(t, dir+"/.dockerignore", "ignored\n")
	write(t, dir+"/ignored", "must stay here")
	return dir
}

func TestTemplateBuild(t *testing.T) {
	t.Parallel()
	needsBuilds(t)
	dir := source(t)
	name := run + "-build"
	args := []string{"template", "build", dir, "--display-name", name, "--description", "Built by a test",
		"--build-arg", "GREETING=hello from the build", "--tag", "stable", "--json"}
	r := call{args: args}.try(t)
	covered(args)
	check(t, r.code == 0, "result %+v", r)
	check(t, strings.Contains(r.stderr, "hello from the build"), "the log is not on stderr: %q", r.stderr)
	built := parse(t, args, r.stdout)
	item, build := fmt.Sprint(built.at("result", "id")), fmt.Sprint(built["id"])
	t.Cleanup(func() {
		if err := deleteCatalogItem("template", item); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	first := fmt.Sprint(built.at("result", "revision"))
	check(t, built["status"] == "succeeded" && built["kind"] == "template", "built %v", built)
	got := asJSON(t, "template", "get", item)
	check(t, got["display_name"] == name && got.at("tags", "stable") == first && got.at("tags", "latest") == first, "template %v", got)
	if controlURL != "" {
		var content []struct {
			Name string `json:"name"`
		}
		need(t, control("GET", "/builds/"+build+"/content", nil, &content))
		names := fmt.Sprint(content)
		check(t, strings.Contains(names, "app/main.py") && !strings.Contains(names, "ignored}"), "the source has %s", names)
	}

	// The result starts.
	ws := id(t, "workspace", "create", "--template", item, "--name", run+"-built", "--label", label, "--timeout", "10m", "--timeout-action", "delete")
	cleanup(t, "workspace", "delete", ws)
	kibo(t, "exec", ws, "--", "true")
	kibo(t, "workspace", "delete", ws, "--yes")

	second := id(t, "template", "revision", "build", item, dir, "--build-arg", "GREETING=again")
	check(t, second != first, "the second revision is %s again", second)

	check(t, contains(t, build, "build", "list", "--kind", "template", "--status", "succeeded"), "%s is not in the list", build)
	check(t, asJSON(t, "build", "get", build)["status"] == "succeeded", "the build has another status")
	check(t, strings.Contains(kibo(t, "build", "logs", build), "hello from the build"), "the log lacks a line")
	log := asJSON(t, "build", "logs", build)
	check(t, log["complete"] == true && strings.Contains(fmt.Sprint(log["data"]), "hello from the build"), "log %v", log)
	check(t, strings.Contains(kibo(t, "build", "logs", "-f", build), "hello from the build"), "the followed log lacks a line")
	tags(t, "template", item, first, second)
}

// packSource is the Containerfile of a Pack with one program. It prints the
// secret "token".
const packSource = "FROM " + base + ` AS build
RUN --mount=type=secret,id=token cat /run/secrets/token && echo " is the secret"
RUN mkdir -p /out/bin && printf '#!/bin/sh\necho from the Pack\n' > /out/bin/e2e-tool && chmod 0755 /out/bin/e2e-tool
FROM scratch
COPY --from=build /out/ /
LABEL app.kibotos.pack.schema=v1 app.kibotos.pack.mount=e2e-tool app.kibotos.pack.path=bin
`

func TestPackBuild(t *testing.T) {
	t.Parallel()
	needsBuilds(t)
	secret := randomHex(12)
	env := []string{"E2E_TOKEN=" + secret}
	masked := strings.Repeat("*", len(secret)) + " is the secret"

	// From a directory, without waiting.
	dir := t.TempDir()
	write(t, dir+"/Containerfile", packSource)
	args := []string{"pack", "build", dir, "--display-name", run + "-pack", "--description", "Built by a test",
		"--secret", "id=token,env=E2E_TOKEN", "--no-wait", "--json"}
	started := parse(t, args, call{args: args, env: env}.ok(t))
	covered(args)
	build := fmt.Sprint(started["id"])
	check(t, buildID.MatchString(build) && started["result"] == nil, "started %v", started)
	log := kibo(t, "build", "logs", "--follow", build)
	built := asJSON(t, "build", "get", build)
	check(t, built["status"] == "succeeded", "built %v\n%s", built, log)
	check(t, strings.Contains(log, masked) && !strings.Contains(log, secret), "log %q", log)
	item, first := fmt.Sprint(built.at("result", "id")), fmt.Sprint(built.at("result", "revision"))
	t.Cleanup(func() {
		if err := deleteCatalogItem("pack", item); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})

	// The program is in the PATH of a workspace.
	if controlURL == "" {
		ws := newWorkspace(t, "--pack", item)
		out := kibo(t, "exec", ws, "--", "sh", "-c", "e2e-tool")
		check(t, out == "from the Pack\n", "the Pack printed %q", out)
		kibo(t, "workspace", "delete", ws, "--yes")
	}

	// A revision from an archive on stdin.
	var archive bytes.Buffer
	files := tar.NewWriter(&archive)
	need(t, files.WriteHeader(&tar.Header{Name: "Containerfile", Mode: 0o644, Size: int64(len(packSource))}))
	_, err := files.Write([]byte(packSource))
	need(t, err)
	need(t, files.Close())
	args = []string{"pack", "revision", "build", item, "-", "--secret", "id=token,env=E2E_TOKEN", "--no-cache", "--json"}
	r := call{args: args, stdin: &archive, env: env}.try(t)
	check(t, r.code == 0 && strings.Contains(r.stderr, masked) && !strings.Contains(r.stdout+r.stderr, secret), "result %+v", r)
	covered(args)
	second := fmt.Sprint(parse(t, args, r.stdout).at("result", "revision"))
	check(t, second != first, "the second revision is %s again", second)
	tags(t, "pack", item, first, second)
}

// TestPackImage converts an image that is no Pack. The conformance server may
// accept it.
func TestPackImage(t *testing.T) {
	t.Parallel()
	needsBuilds(t)
	r := call{args: []string{"pack", "build", "--image", base, "--display-name", run + "-image", "--description", "Is no Pack", "--json"}}.try(t)
	if r.code == 0 && controlURL != "" {
		need(t, deleteCatalogItem("pack", fmt.Sprint(parse(t, nil, r.stdout).at("result", "id"))))
		return
	}
	check(t, r.code == 1 && strings.Contains(r.stderr, `"image_invalid"`) && strings.Contains(r.stderr, "app.kibotos.pack.schema=v1"), "result %+v", r)
}

// buildSlots keeps the parallel tests below the number of builds that an
// organization may run at the same time, which is 3 unless it was changed.
var buildSlots = make(chan struct{}, 2)

// needsBuilds skips the test when the deployment has no online builds, and
// waits until the test may build.
func needsBuilds(t *testing.T) {
	t.Helper()
	buildSlots <- struct{}{}
	t.Cleanup(func() { <-buildSlots })
	r := call{args: []string{"build", "list", "--limit", "1", "--json"}}.try(t)
	unavailable(t, r, "online builds", "template build", "template revision build", "pack build", "pack revision build",
		"build list", "build get", "build logs", "build cancel")
}

func TestBuildFailures(t *testing.T) {
	t.Parallel()
	needsBuilds(t)
	dir := t.TempDir()
	fails(t, 2, "invalid_usage", "template", "build", dir) // no Containerfile
	fails(t, 2, "invalid_usage", "template", "build", dir+"/missing")
	fails(t, 2, "invalid_usage", "pack", "build", "--image", base, "--file", "x")

	write(t, dir+"/Dockerfile", "FROM "+base+"\nRUN echo before the failure\nRUN false\n")
	failure := fails(t, 1, "build_failed", "pack", "build", dir, "--display-name", run+"-failed", "--description", "Fails")
	check(t, strings.Contains(fmt.Sprint(failure["hint"]), "kibo build logs bld_"), "hint %v", failure["hint"])
	build := buildID.FindString(fmt.Sprint(failure["hint"]))
	check(t, asJSON(t, "build", "get", build).at("failure", "code") == "build_failed", "the build has another failure")
	check(t, strings.Contains(kibo(t, "build", "logs", build), "before the failure"), "the log lacks a line")
	failure = fails(t, 1, "invalid_state", "build", "cancel", build, "--yes")
	check(t, strings.Contains(fmt.Sprint(failure["hint"]), "kibo build get"), "hint %v", failure["hint"])

	// Ctrl-C leaves a started build alone and tells how to go on.
	write(t, dir+"/Dockerfile", "FROM "+base+"\nRUN echo the build runs\nRUN sleep 120\n")
	term := onTerminal(t, "pack", "build", dir, "--display-name", run+"-canceled", "--description", "Is canceled")
	term.expectWithin(3*time.Minute, "the build runs") // the workspace of the build has to start
	term.send("\x03")
	term.exits(1)
	text := term.text()
	build = buildID.FindString(text)
	check(t, strings.Contains(text, "kibo build logs -f "+build) && strings.Contains(text, "kibo build cancel "+build), "output %q", text)
	check(t, asJSON(t, "build", "get", build)["status"] == "building", "the build does not go on")
	canceled := asJSON(t, "build", "cancel", build, "--yes")
	check(t, canceled["id"] == build, "canceled %v", canceled)
	eventually(t, "the end of the build", func() bool { return asJSON(t, "build", "get", build)["status"] == "canceled" })
}
