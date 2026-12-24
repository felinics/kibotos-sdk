//go:build e2e

// Package e2e runs every command of the compiled kibo binary against a
// deployment.
//
//	KIBOTOS_API_URL=... KIBOTOS_API_KEY=... go test -tags e2e ./e2e
//
// e2e/conformance.sh does the same with the conformance server. Everything a
// run creates carries its name or label and is deleted at the end. The suite
// never touches the configuration of the user: each kibo process gets its own
// home directory and only the variables below.
//
// What a deployment may lack is skipped, and the summary says why. Set
//
//	KIBOTOS_E2E_TEMPLATE        the template of the workspaces, by default kibotos-coding
//	KIBOTOS_E2E_PACK            any Pack, by default the first one of the platform
//	KIBOTOS_E2E_DESKTOP_PACK    a Pack with a desktop, by default one of the platform
//	KIBOTOS_E2E_TEMPLATE_IMAGE  a pushed image with an ordinary user to register as a template, as repository@digest
//	KIBOTOS_E2E_PACK_IMAGE      a pushed image with the labels of a Pack, for the same
//	KIBOTOS_E2E_SESSION_TOKEN   a user session token, for the organization commands
//	KIBOTOS_E2E_CONSOLE_URL     the console the session belongs to
//	KIBOTOS_E2E_BINARY          the kibo to test, by default one built from this source
//	KIBOTOS_CONTROL_URL         the control API of the conformance server
//
// To run it on a machine without this source, build both programs and copy
// them there. The suite needs nothing else, except SSL_CERT_FILE if the
// certificate of the deployment is not signed by a public authority:
//
//	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o kibo ./cmd/kibo
//	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c -tags e2e -o kibo-e2e ./e2e
//
//	KIBOTOS_API_URL=... KIBOTOS_API_KEY=... KIBOTOS_E2E_BINARY=./kibo ./kibo-e2e -test.v -test.timeout 30m
package e2e

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/felinics/kibotos-sdk/cli/internal/cli"
)

var (
	apiURL     = os.Getenv("KIBOTOS_API_URL")
	apiKey     = os.Getenv("KIBOTOS_API_KEY")
	controlURL = strings.TrimSuffix(os.Getenv("KIBOTOS_CONTROL_URL"), "/")
	template   = cmp.Or(os.Getenv("KIBOTOS_E2E_TEMPLATE"), "kibotos-coding")

	run    = "kibo-e2e-" + randomHex(4)
	label  = "e2e-run=" + run
	binary = os.Getenv("KIBOTOS_E2E_BINARY")
	// home holds the home directory, the only entry of PATH and scratch files.
	home string
	// deadline ends every kibo in time for the cleanup.
	deadline time.Time
)

func randomHex(n int) string {
	out := make([]byte, n)
	rand.Read(out)
	return hex.EncodeToString(out)
}

func TestMain(m *testing.M) {
	flag.Parse()
	os.Exit(suite(m))
}

func suite(m *testing.M) int {
	if apiURL == "" || apiKey == "" {
		fmt.Fprintln(os.Stderr, "Set KIBOTOS_API_URL and KIBOTOS_API_KEY, or run e2e/conformance.sh.")
		return 2
	}
	var err error
	if home, err = os.MkdirTemp("", "kibo-e2e-"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	defer os.RemoveAll(home)
	if err := prepare(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if timeout := flag.Lookup("test.timeout").Value.(flag.Getter).Get().(time.Duration); timeout > 0 {
		deadline = time.Now().Add(timeout - min(timeout/3, 2*time.Minute))
	} else {
		deadline = time.Now().Add(time.Hour)
	}
	// An interrupted run cleans up as well.
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-interrupted
		signal.Stop(interrupted) // a second one ends the suite at once
		fmt.Fprintln(os.Stderr, "Interrupted, deleting what this run created.")
		sweep()
		os.RemoveAll(home)
		os.Exit(130)
	}()

	fmt.Printf("run %s against %s\n", run, apiURL)
	code := m.Run()
	if err := sweep(); err != nil {
		fmt.Fprintln(os.Stderr, "cleanup:", err)
		code = max(code, 1)
	}
	if err := summary(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = max(code, 1)
	}
	if err := violations(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = max(code, 1)
	}
	return code
}

// prepare builds kibo and a PATH without a browser. The stand-in for the
// browser writes down what it was asked to open.
func prepare() error {
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		return err
	}
	script := "#!/bin/sh\necho \"$1\" >>\"$KIBO_E2E_BROWSER\"\n"
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			return err
		}
	}
	if binary != "" {
		var err error
		if binary, err = filepath.Abs(binary); err == nil {
			_, err = os.Stat(binary)
		}
		return err
	}
	binary = filepath.Join(home, "kibo")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, "../cmd/kibo")
	build.Stdout, build.Stderr = os.Stderr, os.Stderr
	return build.Run()
}

// coverage records which commands a test ran with success, and why others
// could not be tried.
var coverage = struct {
	sync.Mutex
	root    *cobra.Command
	ran     map[string]bool
	skipped map[string]string
	notes   []string
}{ran: map[string]bool{}, skipped: map[string]string{}}

// commands returns every command that does something, by its path.
func commands() []string {
	var out []string
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		// A group only prints its help, unless it has flags of its own.
		if c.HasParent() && (!c.HasSubCommands() || c.LocalNonPersistentFlags().HasFlags()) {
			out = append(out, c.CommandPath())
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(tree())
	return out
}

// tree needs the lock of coverage, except at the end.
func tree() *cobra.Command {
	if coverage.root == nil {
		coverage.root = cli.NewRootCommand(cli.Options{EnvLookup: func(string) string { return "" }})
		coverage.root.InitDefaultHelpCmd()
		coverage.root.InitDefaultCompletionCmd()
	}
	return coverage.root
}

func covered(args []string) {
	coverage.Lock()
	defer coverage.Unlock()
	if cmd, _, err := tree().Find(args); err == nil {
		coverage.ran[cmd.CommandPath()] = true
	}
}

// skip ends a test of commands that the deployment does not allow to test.
func skip(t *testing.T, reason string, commands ...string) {
	t.Helper()
	coverage.Lock()
	for _, command := range commands {
		coverage.skipped["kibo "+command] = reason
	}
	coverage.Unlock()
	t.Skip("SKIP: " + reason)
}

// note reports a part of a test that the deployment does not allow.
func note(t *testing.T, format string, args ...any) {
	t.Helper()
	text := t.Name() + ": " + fmt.Sprintf(format, args...)
	t.Log(text)
	coverage.Lock()
	defer coverage.Unlock()
	coverage.notes = append(coverage.notes, text)
}

// summary fails when a command has no test that ran it.
func summary() error {
	all := commands()
	var ran int
	var missing []string
	for _, command := range all {
		reason, skipped := coverage.skipped[command]
		switch {
		case coverage.ran[command]:
			ran++
		case skipped:
			fmt.Printf("skipped `%s`: %s\n", command, reason)
		default:
			missing = append(missing, command)
		}
	}
	slices.Sort(coverage.notes)
	for _, text := range coverage.notes {
		fmt.Println("skipped a part of", text)
	}
	fmt.Printf("commands: %d of %d ran, %d skipped\n", ran, len(all), len(all)-ran-len(missing))
	if len(missing) == 0 || flag.Lookup("test.run").Value.String() != "" {
		return nil
	}
	return fmt.Errorf("no test ran these commands:\n  %s", strings.Join(missing, "\n  "))
}

// violations asks the conformance server whether kibo kept to the contracts.
func violations() error {
	if controlURL == "" {
		return nil
	}
	var report struct {
		Violations []json.RawMessage `json:"violations"`
	}
	if err := control(http.MethodGet, "/report", nil, &report); err != nil {
		return err
	}
	fmt.Printf("contract violations: %d\n", len(report.Violations))
	if len(report.Violations) == 0 {
		return nil
	}
	return fmt.Errorf("kibo violated the contracts: %s", report.Violations)
}

// control calls the control API of the conformance server.
func control(method, path string, body, into any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, controlURL+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if data, err = io.ReadAll(resp.Body); err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %s %s", method, path, resp.Status, data)
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(data, into)
}

// call is one kibo process.
type call struct {
	args  []string
	stdin io.Reader
	dir   string
	env   []string
	ctx   context.Context
}

type result struct {
	code           int
	stdout, stderr string
}

func (c call) command() (*exec.Cmd, context.CancelFunc) {
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	cmd := exec.CommandContext(ctx, binary, c.args...)
	cmd.Dir, cmd.Stdin = c.dir, c.stdin
	if cmd.Dir == "" {
		cmd.Dir = home
	}
	cmd.Env = append([]string{
		"HOME=" + home,
		"PATH=" + filepath.Join(home, "bin") + ":/usr/bin:/bin",
		"TMPDIR=" + home,
		"KIBO_CONFIG_DIR=" + filepath.Join(home, "config"),
		"KIBO_E2E_BROWSER=" + filepath.Join(home, "browser"),
		"KIBOTOS_API_URL=" + apiURL,
		"KIBOTOS_API_KEY=" + apiKey,
		"GORACE=atexit_sleep_ms=0", // for a kibo built with -race
	}, c.env...)
	for _, name := range []string{"SSL_CERT_FILE", "SSL_CERT_DIR", "HTTPS_PROXY", "NO_PROXY"} {
		if value := os.Getenv(name); value != "" {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	return cmd, cancel
}

func (c call) run() (result, error) {
	cmd, cancel := c.command()
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return result{}, err
	}
	if cmd.ProcessState.ExitCode() == 0 {
		covered(c.args)
	}
	return result{cmd.ProcessState.ExitCode(), stdout.String(), stderr.String()}, nil
}

// try runs kibo and returns whatever happens.
func (c call) try(t *testing.T) result {
	t.Helper()
	r, err := c.run()
	if err != nil {
		t.Fatalf("kibo %s: %v", strings.Join(c.args, " "), err)
	}
	return r
}

// ok runs kibo, which has to succeed, and returns its stdout.
func (c call) ok(t *testing.T) string {
	t.Helper()
	r := c.try(t)
	if r.code != 0 {
		t.Fatalf("kibo %s: exit status %d\n%s%s", strings.Join(c.args, " "), r.code, r.stdout, r.stderr)
	}
	return r.stdout
}

func kibo(t *testing.T, args ...string) string {
	t.Helper()
	return call{args: args}.ok(t)
}

// id runs kibo with -q and returns the identifier it prints.
func id(t *testing.T, args ...string) string {
	t.Helper()
	out := kibo(t, append(args, "-q")...)
	if strings.Count(out, "\n") != 1 || strings.TrimSpace(out) == "" {
		t.Fatalf("kibo %s -q printed %q", strings.Join(args, " "), out)
	}
	return strings.TrimSpace(out)
}

// object is the JSON output of a command.
type object map[string]any

// at returns the value behind a path of keys, or nil.
func (o object) at(keys ...string) any {
	var value any = map[string]any(o)
	for _, key := range keys {
		fields, _ := value.(map[string]any)
		value = fields[key]
	}
	return value
}

func (o object) list(key string) []object {
	items, _ := o[key].([]any)
	out := make([]object, 0, len(items))
	for _, item := range items {
		fields, _ := item.(map[string]any)
		out = append(out, fields)
	}
	return out
}

func parse(t *testing.T, args []string, text string) object {
	t.Helper()
	var out object
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("kibo %s printed no JSON object: %v\n%s", strings.Join(args, " "), err, text)
	}
	return out
}

// asJSON runs kibo with --json and returns the object it prints.
func asJSON(t *testing.T, args ...string) object {
	t.Helper()
	args = withFlags(args, "--json")
	return parse(t, args, kibo(t, args...))
}

// withFlags adds flags before the "--" of the arguments.
func withFlags(args []string, flags ...string) []string {
	i := slices.Index(args, "--")
	if i < 0 {
		i = len(args)
	}
	return slices.Concat(args[:i], flags, args[i:])
}

// fails runs kibo with --json, which has to end with this status, and returns
// the error it prints.
func fails(t *testing.T, status int, code string, args ...string) object {
	t.Helper()
	args = withFlags(args, "--json")
	r := call{args: args}.try(t)
	if r.code != status {
		t.Fatalf("kibo %s: exit status %d, want %d\n%s%s", strings.Join(args, " "), r.code, status, r.stdout, r.stderr)
	}
	failure, _ := parse(t, args, lastObject(r.stderr))["error"].(map[string]any)
	if failure["code"] != code || failure["message"] == "" || failure["exit_code"] != float64(status) {
		t.Fatalf("kibo %s: error %v, want the code %s", strings.Join(args, " "), failure, code)
	}
	return failure
}

// lastObject cuts off progress lines before the error object.
func lastObject(stderr string) string {
	if i := strings.LastIndex("\n"+stderr, "\n{\n"); i >= 0 {
		return stderr[i:]
	}
	return stderr
}

// cleanup deletes something at the end of the test, also after a failure. It
// is patient while something else still uses it.
func cleanup(t *testing.T, args ...string) {
	t.Helper()
	t.Cleanup(func() {
		if err := remove(args...); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
}

func remove(args ...string) error {
	for wait := 100 * time.Millisecond; ; wait *= 2 {
		// The cleanup happens after the deadline if need be.
		r, err := call{args: append(args, "--yes", "--json")}.run()
		switch {
		case err != nil:
			return err
		case r.code == 0 || strings.Contains(r.stderr, `_not_found"`) || strings.Contains(r.stderr, `"not_found"`):
			return nil
		case wait > 20*time.Second:
			return fmt.Errorf("kibo %s: %s", strings.Join(args, " "), r.stderr)
		}
		time.Sleep(wait)
	}
}

// sweep deletes what is left of this run. Workspaces go first, because they
// hold the rest.
func sweep() error {
	deadline = time.Now().Add(2 * time.Minute)
	var errs []error
	for _, kind := range []string{"workspace", "volume", "egress", "resolver"} {
		for _, item := range left(kind, &errs, "--label", label) {
			fmt.Println("cleanup:", kind, item.at("id"))
			errs = append(errs, remove(kind, "delete", fmt.Sprint(item.at("id"))))
		}
	}
	for _, kind := range []string{"template", "pack"} {
		for _, item := range left(kind, &errs) {
			if name, _ := item.at("display_name").(string); strings.HasPrefix(name, run) {
				fmt.Println("cleanup:", kind, item.at("id"))
				errs = append(errs, deleteCatalogItem(kind, fmt.Sprint(item.at("id"))))
			}
		}
	}
	return errors.Join(errs...)
}

func left(kind string, errs *[]error, flags ...string) []object {
	r, err := call{args: append([]string{kind, "list", "--json"}, flags...)}.run()
	var page object
	if err == nil && r.code != 0 {
		err = errors.New(r.stderr)
	}
	if err == nil {
		err = json.Unmarshal([]byte(r.stdout), &page)
	}
	if err != nil {
		*errs = append(*errs, fmt.Errorf("list %s: %w", kind, err))
	}
	var out []object
	for _, item := range page.list("data") {
		if item["status"] != "deleting" && item["status"] != "deleted" {
			out = append(out, item)
		}
	}
	return out
}

func check(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Errorf(format, args...)
	}
}

func need(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	need(t, os.MkdirAll(filepath.Dir(path), 0o755))
	need(t, os.WriteFile(path, []byte(content), 0o644))
}

// eventually repeats a check until it succeeds.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s did not happen in time", what)
		}
	}
}

// contains reports whether a list command prints this ID.
func contains(t *testing.T, id string, args ...string) bool {
	t.Helper()
	ids := strings.Fields(kibo(t, append(args, "-q")...))
	quiet := slices.Contains(ids, id)
	page := asJSON(t, args...)
	inJSON := slices.ContainsFunc(page.list("data"), func(item object) bool { return item["id"] == id })
	table := strings.Contains(kibo(t, args...), id)
	check(t, quiet == inJSON && quiet == table, "kibo %s: %s is in -q: %t, --json: %t, table: %t", strings.Join(args, " "), id, quiet, inJSON, table)
	return quiet
}

func parseQuietly(text string) object {
	var out object
	_ = json.Unmarshal([]byte(text), &out)
	return out
}
