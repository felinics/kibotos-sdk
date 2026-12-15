package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPlanCopy(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		want    copyPlan
		wantErr string
	}{
		{"upload", []string{"./a", "dev:/x"}, copyPlan{Upload: true, Ref: "dev", Remote: "/x", Local: "./a"}, ""},
		{"download", []string{"dev:/x", "./a"}, copyPlan{Ref: "dev", Remote: "/x", Local: "./a"}, ""},
		{"windows drive is local", []string{`C:\tmp\a.txt`, "dev:/x"}, copyPlan{Upload: true, Ref: "dev", Remote: "/x", Local: `C:\tmp\a.txt`}, ""},
		{"empty upload target", []string{"./a", "dev:"}, copyPlan{Upload: true, Ref: "dev", Local: "./a"}, ""},
		{"missing workspace upload", []string{"./a", ":/x"}, copyPlan{Upload: true, Remote: "/x", Local: "./a"}, ""},
		{"missing workspace download", []string{":/x", "./a"}, copyPlan{Remote: "/x", Local: "./a"}, ""},
		{"lone local", []string{"./a"}, copyPlan{Upload: true, Local: "./a"}, ""},
		{"lone remote", []string{"dev:/x"}, copyPlan{Ref: "dev", Remote: "/x"}, ""},
		{"lone workspace", []string{"dev:"}, copyPlan{Ref: "dev"}, ""},
		{"no args", nil, copyPlan{}, "cp requires a source and a destination"},
		{"both local", []string{"./a", "./b"}, copyPlan{}, "cp requires one local path and one workspace:path"},
		{"both remote", []string{"a:/x", "b:/y"}, copyPlan{}, "cp requires one local path and one workspace:path"},
		{"too many", []string{"a", "b", "c"}, copyPlan{}, "cp takes at most a source and a destination"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := planCopy(tc.args)
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("plan = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestFilesLocalPathsBeforeAuth(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir("adir", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("file.txt", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newTestHarness(t, &http.Client{Transport: cliRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
		return nil, nil
	})})
	for _, tc := range []struct {
		args []string
		want string
		hint string
	}{
		{[]string{"files", "put", "wks_test", "./a"}, `local file "./a" does not exist`, ""},
		{[]string{"files", "put", "wks_test", "adir"}, `local path "adir" is a directory; kibo copies one file`, "Pass a file path, or archive the directory first."},
		{[]string{"files", "put", "wks_test", "-"}, "Remote destination path is required", ""},
		{[]string{"files", "put", "wks_test", "-", "/app/"}, `remote path "/app/" needs a file name when uploading from stdin`, ""},
		{[]string{"files", "get", "wks_test", "/x", "./out/x"}, `local directory "./out" does not exist`, ""},
		{[]string{"files", "get", "wks_test", "/", "."}, `cannot derive a file name from remote path "/"`, ""},
		{[]string{"cp", "./a", "wks_test:/x"}, `local file "./a" does not exist`, ""},
		{[]string{"cp", "adir", "wks_test:/x"}, `local path "adir" is a directory`, ""},
		{[]string{"cp", "wks_test:/x", "./out/x"}, `local directory "./out" does not exist`, ""},
		{[]string{"cp", "file.txt", ":/x"}, "workspace", "Name the workspace before the colon, for example `kibo cp ./a dev:/x`."},
	} {
		for _, flag := range []string{"--no-input", "--json"} {
			t.Run(tc.want+flag, func(t *testing.T) {
				stdout, stderr := guidedResult(t, h, "", ExitUsage, append(append([]string{}, tc.args...), flag)...)
				if flag == "--no-input" {
					requireText(t, stderr, tc.want, tc.hint)
				} else {
					requireText(t, stderr, `"exit_code": 2`, strings.ReplaceAll(tc.want, `"`, `\"`))
				}
				if stdout != "" {
					t.Fatalf("stdout = %q", stdout)
				}
			})
		}
	}
}

func TestFilesDownloadIntoDirectory(t *testing.T) {
	const get = "/v1/workspaces/wks_test/files/content?path=%2Fdata%2Freport.txt"
	for _, target := range []string{"dir", "dir/", "."} {
		t.Run(target, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			if err := os.Mkdir("dir", 0o755); err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(root, "dir", "report.txt")
			if target == "." {
				want = filepath.Join(root, "report.txt")
			}
			h := wave3Harness(t, expectedRequest{"GET", get, "", "body"})
			expectSuccess(t, h, "files", "get", "wks_test", "/data/report.txt", target)
			if got, err := os.ReadFile(want); err != nil || string(got) != "body" {
				t.Fatalf("%s = %q, %v", want, got, err)
			}
		})
	}
}

func TestFilesPutDefaults(t *testing.T) {
	source := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(source, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	const put = "/v1/workspaces/wks_test/files/content?path="
	h := wave3Harness(t,
		expectedRequest{"PUT", put + ".%2Fupload.txt", "data", `{"path":"./upload.txt"}`},
		expectedRequest{"PUT", put + "%2Fapp%2Fupload.txt", "data", `{"path":"/app/upload.txt"}`},
		expectedRequest{"PUT", put + ".%2Fupload.txt", "data", `{"path":"./upload.txt"}`},
	)
	expectSuccess(t, h, "files", "put", "wks_test", source)
	expectSuccess(t, h, "files", "put", "wks_test", source, "/app/")
	expectSuccess(t, h, "files", "put", "wks_test", source, ".")
}

func TestCopyGuided(t *testing.T) {
	const files = wave3Workspace + "/files/content"
	source := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(source, []byte("upload body"), 0o600); err != nil {
		t.Fatal(err)
	}
	list := expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList}
	for _, tc := range []struct {
		name, input string
		args        []string
		requests    []expectedRequest
		prompts     []string
		reject      []string
		wantFile    string
	}{
		{"menu upload", "1\n\n" + source + "\n", nil,
			[]expectedRequest{list, {"PUT", files + "?path=.%2Fupload.txt", "upload body", `{"path":"./upload.txt"}`}},
			[]string{"What do you want to copy?", "Upload a local file to a workspace", "Download a workspace file to this machine", "Select an available workspace:", "Local file path:"},
			[]string{"offline", "Remote destination path"}, ""},
		{"menu download", "2\n\n/app/file\n\n", nil,
			[]expectedRequest{list, {"GET", files + "?path=%2Fapp%2Ffile", "", "file bytes"}},
			[]string{"What do you want to copy?", "Remote path:", "Local file (- for stdout) [./file]:"}, []string{"offline"}, "file"},
		{"lone local", "\n", []string{source},
			[]expectedRequest{list, {"PUT", files + "?path=.%2Fupload.txt", "upload body", `{"path":"./upload.txt"}`}},
			[]string{"Select an available workspace:", "dev (wks_test)"}, []string{"offline", "wks_other"}, ""},
		{"lone remote", "", []string{"wks_test:/app/file"},
			[]expectedRequest{{"GET", files + "?path=%2Fapp%2Ffile", "", "file bytes"}}, nil, nil, "file"},
		{"missing workspace", "\n", []string{source, ":/app/x"},
			[]expectedRequest{list, {"PUT", files + "?path=%2Fapp%2Fx", "upload body", `{"path":"/app/x"}`}},
			[]string{"Select an available workspace:"}, []string{"offline", "wks_other"}, ""},
		{"workspace only upload", "", []string{source, "wks_test:"},
			[]expectedRequest{{"PUT", files + "?path=.%2Fupload.txt", "upload body", `{"path":"./upload.txt"}`}}, nil, nil, ""},
		{"workspace only download", "/app/file\n", []string{"wks_test:"},
			[]expectedRequest{{"GET", files + "?path=%2Fapp%2Ffile", "", "file bytes"}}, []string{"Remote path:"}, nil, "file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			h := wave3Harness(t, tc.requests...)
			out, errOut := guidedResult(t, h, tc.input, ExitOK, append([]string{"cp"}, tc.args...)...)
			requireText(t, errOut, tc.prompts...)
			rejectText(t, errOut, tc.reject...)
			if tc.wantFile != "" {
				if got, err := os.ReadFile(tc.wantFile); err != nil || string(got) != "file bytes" {
					t.Errorf("%s = %q, %v", tc.wantFile, got, err)
				}
			}
			if tc.wantFile != "" && out != "./file\n" {
				t.Errorf("stdout = %q, want the saved path", out)
			}
		})
	}
}

func TestCopyNonInteractive(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("a.txt", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newTestHarness(t, &http.Client{Transport: cliRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
		return nil, nil
	})})
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{nil, []string{"cp requires a source and a destination", "kibo cp ./report.txt dev:/data/"}},
		{[]string{"a.txt"}, []string{"cp requires a source and a destination", "kibo cp ./report.txt dev:/data/"}},
		{[]string{"a.txt", ":/x"}, []string{"Name the workspace before the colon, for example `kibo cp ./a dev:/x`."}},
		{[]string{":/x", "a.txt"}, []string{"Name the workspace before the colon"}},
		{[]string{":/x"}, []string{"Name the workspace before the colon, for example `kibo cp ./a dev:/x`."}},
		{[]string{"wks_test:"}, []string{"remote path is required"}},
		{[]string{"wks_test:", "./a"}, []string{"remote path is required"}},
	} {
		for _, flag := range []string{"--no-input", "--json"} {
			t.Run(flagName(tc.args)+flag, func(t *testing.T) {
				stdout, stderr := guidedResult(t, h, "", ExitUsage, append(append([]string{"cp"}, tc.args...), flag)...)
				requireText(t, stderr, tc.want...)
				if stdout != "" {
					t.Fatalf("stdout = %q", stdout)
				}
			})
		}
	}
}

func flagName(args []string) string {
	name := "cp"
	for _, a := range args {
		name += " " + a
	}
	return name + " "
}

func TestRemoteBaseNameRejectsUnsafeNames(t *testing.T) {
	for remote, want := range map[string]string{
		"/data/report.txt": "report.txt", "/data/": "", "/": "", "": "", "..": "", ".": "",
		`/data/..\evil`: "", `/data/a\b`: "", `..\..\x`: "",
	} {
		if got := remoteBaseName(remote); got != want {
			t.Errorf("remoteBaseName(%q) = %q, want %q", remote, got, want)
		}
	}
	if _, err := localDownloadPath(".", `/data/a\b`); err == nil || !strings.Contains(err.Error(), "cannot derive a file name") {
		t.Errorf("err = %v", err)
	}
}

func TestOptionalFileArgumentWithoutDefault(t *testing.T) {
	a := &App{}
	a.flagNoInput = true
	err := a.runFileCommand(t.Context(), "x", "wks_test", nil, []fileArgument{{label: "Thing", optional: true}}, nil)
	if err == nil || !strings.Contains(err.Error(), "Thing is required") {
		t.Fatalf("err = %v", err)
	}
}
