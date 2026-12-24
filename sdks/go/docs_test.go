package kibotos

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const docsImports = `context crypto/tls encoding/json errors fmt io io/fs log net net/http os os/signal path strings syscall time embed`

// A block without a package clause can use these variables. The blank lines
// keep the inner scope apart, so that the block can declare them again.
const docsPrelude = `
func _(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, request *http.Request, data []byte, err error) error {
	{
%s
	}
	return nil
}
`

// The Go code in the documentation compiles.
func TestDocsCompile(t *testing.T) {
	const module = "github.com/felinics/kibotos-sdk/sdks/go"
	args := append([]string{"list", "-export", "-deps", "-f", "{{.ImportPath}}={{.Export}}", module}, strings.Fields(docsImports)...)
	var stderr bytes.Buffer
	list := exec.Command("go", args...)
	list.Stderr = &stderr
	out, err := list.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, &stderr)
	}
	exports := map[string]string{}
	for line := range strings.Lines(string(out)) {
		name, file, _ := strings.Cut(strings.TrimSpace(line), "=")
		exports[name] = file
	}
	fset := token.NewFileSet()
	packages := importer.ForCompiler(fset, "gc", func(name string) (io.ReadCloser, error) {
		if exports[name] == "" {
			return nil, errors.New("docs_test.go does not know the package " + name)
		}
		return os.Open(exports[name])
	})

	files, err := filepath.Glob("docs/*.mdx")
	if err != nil {
		t.Fatal(err)
	}
	blocks, block := 0, regexp.MustCompile("(?ms)^```go\n(.*?)^```$")
	for _, name := range append(files, "README.md", "CHANGELOG.md") {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range block.FindAllSubmatchIndex(text, -1) {
			blocks++
			code := string(text[match[2]:match[3]])
			at := fmt.Sprintf("%s:%d", name, bytes.Count(text[:match[2]], []byte("\n"))+1)
			if !strings.HasPrefix(code, "package ") {
				var header strings.Builder
				header.WriteString("package docs\nimport kibotos \"" + module + "\"\nimport ctrlv1 \"" + module + "/rpc/kibotos/ctrl/v1\"\n")
				for _, name := range strings.Fields(docsImports) {
					fmt.Fprintf(&header, "import %q\n", name)
				}
				code = header.String() + fmt.Sprintf(docsPrelude, "//line "+at+"\n"+code)
			} else {
				code = "//line " + at + "\n" + code
			}
			file, err := parser.ParseFile(fset, at, code, parser.SkipObjectResolution|parser.ParseComments)
			if err != nil {
				t.Error(err)
				continue
			}
			config := types.Config{Importer: packages, Error: func(err error) {
				// Unused variables and imports are fine in a short example.
				if problem, ok := err.(types.Error); !ok || !problem.Soft {
					t.Error(err)
				}
			}}
			config.Check("docs", fset, []*ast.File{file}, nil)
		}
	}
	if blocks < 40 {
		t.Errorf("only %d blocks were found", blocks)
	}
}
