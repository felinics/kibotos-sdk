package kibotos

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// Every operation of the contracts is used somewhere in the SDK. That it works
// is what the e2e suite proves.
func TestEveryOperationIsUsed(t *testing.T) {
	if _, err := os.Stat("../../contracts"); err != nil {
		t.Skip("the contracts are only in the repository, not in the module:", err)
	}
	var source strings.Builder
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		source.Write(data)
	}
	operation := regexp.MustCompile(`(?m)^ +operationId: (\w+)$`)
	// These describe the API itself, and the parts of a resumable upload go to
	// an address that the server names. The requests for a single volume drop
	// all other volumes; AttachVolume and DetachVolume use setWorkspaceVolumes.
	skipped := []string{
		"getOpenAPIJSON", "getOpenAPIYAML", "createUpload", "appendUpload", "getUploadOffset", "cancelUpload",
		"attachWorkspaceVolume", "detachWorkspaceVolume",
	}
	count := 0
	for file, pkg := range map[string]string{"v1.yaml": "v1", "dataplane/openapi.yaml": "files"} {
		data, err := os.ReadFile("../../contracts/" + file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range operation.FindAllStringSubmatch(string(data), -1) {
			id := match[1]
			if count++; slices.Contains(skipped, id) {
				continue
			}
			call := regexp.MustCompile(`\b` + pkg + `\.New` + strings.ToUpper(id[:1]) + id[1:] + `Request(WithBody)?\(`)
			if !call.MatchString(source.String()) {
				t.Errorf("nothing calls %s", id)
			}
		}
	}
	if count < 70 {
		t.Errorf("only %d operations were found", count)
	}
}

// The update requests are written by hand, because they tell a field that is
// left alone from one that is removed.
func TestUpdateRequestsHaveAllFields(t *testing.T) {
	fields := func(of any) (out []string) {
		for _, field := range reflect.VisibleFields(reflect.TypeOf(of)) {
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			out = append(out, name)
		}
		slices.Sort(out)
		return out
	}
	for _, pair := range [][2]any{
		{UpdateWorkspaceRequest{}, v1.UpdateWorkspaceRequest{}},
		{UpdateVolumeRequest{}, v1.UpdateVolumeRequest{}},
		{UpdateEgressRequest{}, v1.UpdateEgressRequest{}},
		{UpdateResolverRequest{}, v1.UpdateResolverRequest{}},
	} {
		if got, want := fields(pair[0]), fields(pair[1]); !slices.Equal(got, want) {
			t.Errorf("%T has the fields %v, the contract has %v", pair[0], got, want)
		}
	}
}

// An option that a call does not know is an error for every method, and no
// request is sent.
func TestUnknownOptionsAreErrors(t *testing.T) {
	special := map[string]RequestOption{
		optionWithoutWait: WithoutWait(), optionWaitTimeout: WithWaitTimeout(1), optionForce: WithForce(),
		optionStartTimeout: WithStartTimeout(Timeout{Seconds: 1}),
	}
	known := map[string][]string{
		"WorkspacesService.Create": {optionWithoutWait, optionWaitTimeout},
		"Workspace.Start":          {optionWithoutWait, optionWaitTimeout, optionStartTimeout},
		"Workspace.Stop":           {optionWithoutWait, optionWaitTimeout, optionForce},
	}
	client, err := NewClient("key", WithBaseURL("http://127.0.0.1:1"), WithMaxRetries(0))
	if err != nil {
		t.Fatal(err)
	}
	ws := client.Workspaces.Ref("ws")
	ws.DirectoriesRevision = 1
	targets := []any{client, ws}
	services := reflect.ValueOf(client).Elem()
	for i := range services.NumField() {
		if field := services.Type().Field(i); field.IsExported() {
			targets = append(targets, services.Field(i).Interface())
		}
	}
	optionType, checked := reflect.TypeFor[RequestOption](), 0
	for _, target := range targets {
		value := reflect.ValueOf(target)
		for i := range value.NumMethod() {
			method, call := value.Type().Method(i), value.Method(i)
			if !call.Type().IsVariadic() || call.Type().In(call.Type().NumIn()-1).Elem() != optionType {
				continue
			}
			name := value.Type().Elem().Name() + "." + method.Name
			for option, apply := range special {
				if slices.Contains(known[name], option) {
					continue
				}
				checked++
				if err := callWith(t, call, apply); err == nil || !strings.Contains(err.Error(), option) {
					t.Errorf("%s(%s) = %v", name, option, err)
				}
			}
		}
	}
	if checked < 200 {
		t.Errorf("only %d calls were checked", checked)
	}
}

// callWith calls a method with values that are valid enough and one option.
func callWith(t *testing.T, call reflect.Value, option RequestOption) error {
	args := []reflect.Value{}
	for i := range call.Type().NumIn() - 1 {
		in := call.Type().In(i)
		arg := reflect.New(in).Elem()
		switch {
		case in == reflect.TypeFor[context.Context]():
			arg = reflect.ValueOf(t.Context())
		case in.Kind() == reflect.String:
			arg.SetString("x")
		case in.Kind() == reflect.Int:
			arg.SetInt(1)
		case in == reflect.TypeFor[Timeout]():
			arg = reflect.ValueOf(Timeout{Seconds: 1})
		case in == reflect.TypeFor[BuildRequest]():
			arg = reflect.ValueOf(BuildRequest{Image: "x"})
		}
		args = append(args, arg)
	}
	out := call.Call(append(args, reflect.ValueOf(option)))
	last := out[len(out)-1]
	if last.Kind() == reflect.Func { // an iterator
		var err error
		yield := reflect.MakeFunc(last.Type().In(0), func(values []reflect.Value) []reflect.Value {
			err, _ = values[1].Interface().(error)
			return []reflect.Value{reflect.ValueOf(false)}
		})
		last.Call([]reflect.Value{yield})
		return err
	}
	err, _ := last.Interface().(error)
	return err
}
