package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

func (a *App) newFilesCmd() *cobra.Command {
	root := &cobra.Command{Use: "files", Short: "Browse and transfer workspace files"}
	var user string
	root.PersistentFlags().StringVar(&user, "user", "", "Workspace user for permissions and relative paths")

	var depth int
	list := a.fileCmd("ls [workspace] [path]", "List a workspace directory", 2, nil, func(_ []string) error {
		if depth < 1 || uint64(depth) > 1<<32-1 {
			return usageError("--depth must be between 1 and 4294967295")
		}
		return nil
	}, func(ctx context.Context, ws *kibotos.Workspace, args []string) error {
		dir := "."
		if len(args) > 0 {
			dir = args[0]
		}
		files := workspaceFiles(ws, user)
		entries, err := files.ReadTree(ctx, dir, depth)
		if err != nil {
			return err
		}
		p := a.printer()
		if p.IsJSON() {
			if dir, err = absoluteRemotePath(ctx, files, dir); err != nil {
				return err
			}
			views := make([]fileEntry, len(entries))
			for i := range entries {
				views[i] = viewFile(&entries[i])
			}
			return p.JSON(struct {
				Path    string      `json:"path"`
				Entries []fileEntry `json:"entries"`
			}{dir, views})
		}
		if p.IsQuiet() {
			for _, entry := range entries {
				if err := p.ID(entry.Path); err != nil {
					return err
				}
			}
			return nil
		}
		rows := make([][]string, 0, len(entries))
		for i := range entries {
			entry := viewFile(&entries[i])
			rows = append(rows, []string{entry.Path, entry.Type, entry.Mode, fmt.Sprint(entry.SizeBytes), output.FormatTimePtr(entry.ModifiedAt)})
		}
		return p.Table([]string{"PATH", "TYPE", "MODE", "BYTES", "MODIFIED"}, rows)
	})
	list.Flags().IntVar(&depth, "depth", 1, "Number of directory levels to include")
	stat := a.fileCmd("stat [workspace] [path]", "Show file or directory attributes", 2, []fileArgument{{label: "Remote path"}}, nil, func(ctx context.Context, ws *kibotos.Workspace, args []string) error {
		return a.renderFile(workspaceFiles(ws, user).Stat(ctx, args[0]))
	})

	var byteRange string
	get := a.fileCmd("get [workspace] [path] [local-file|-]", "Download a file (defaults to stdout)", 3, a.getFileArguments(), func(args []string) error {
		if a.printer().IsJSON() && (len(args) < 3 || args[2] == "-" || args[2] == "") {
			return usageErrorWithHint("Pass a local destination file after the remote path.", "files get --json requires a local destination file")
		}
		_, err := parseByteRange(byteRange)
		return err
	}, func(ctx context.Context, ws *kibotos.Workspace, args []string) error {
		local := "-"
		if len(args) == 2 {
			local = args[1]
		}
		return a.downloadFile(ctx, workspaceFiles(ws, user), args[0], local, byteRange, 0)
	})
	get.Flags().StringVar(&byteRange, "range", "", "Byte range, for example bytes=0-1023")

	var write uploadOptions
	put := a.fileCmd("put [workspace] [local-file|-] [path]", "Upload a file from disk or stdin", 3, putFileArguments(validateLocalFile),
		func(_ []string) error { return validateFileMode(write.mode) }, func(ctx context.Context, ws *kibotos.Workspace, args []string) error {
			return a.uploadFile(ctx, workspaceFiles(ws, user), args[0], args[1], write)
		})
	put.Flags().StringVar(&write.mode, "mode", "", "Octal permissions, for example 0644")
	put.Flags().BoolVar(&write.createOnly, "create-only", false, "Fail if the destination exists")

	var dirMode string
	mkdir := a.fileCmd("mkdir [workspace] [path]", "Create a workspace directory", 2,
		[]fileArgument{{label: "Directory path"}}, func(_ []string) error { return validateFileMode(dirMode) }, func(ctx context.Context, ws *kibotos.Workspace, args []string) error {
			files := workspaceFiles(ws, user)
			if err := files.MkdirAll(ctx, args[0], fileMode(dirMode)); err != nil {
				return err
			}
			return a.renderFile(files.Stat(ctx, args[0]))
		})
	mkdir.Flags().StringVar(&dirMode, "mode", "", "Octal permissions, for example 0755")
	mv := a.fileCmd("mv [workspace] [source] [destination]", "Move or rename a workspace file", 3,
		[]fileArgument{{label: "Source path"}, {label: "Destination path"}}, nil, func(ctx context.Context, ws *kibotos.Workspace, args []string) error {
			files := workspaceFiles(ws, user)
			if err := files.Rename(ctx, args[0], args[1]); err != nil {
				return err
			}
			return a.renderFile(files.Stat(ctx, args[1]))
		})
	rm := a.fileCmd("rm [workspace] [path]", "Delete a workspace file or directory", 2, []fileArgument{{label: "Remote path to delete"}}, nil, func(ctx context.Context, ws *kibotos.Workspace, args []string) error {
		ok, err := a.confirmDestructive(fmt.Sprintf("Delete %q from %s?", args[0], ws.ID))
		if err != nil {
			return err
		}
		if !ok {
			return prompt.ErrCancelled
		}
		if err := workspaceFiles(ws, user).Remove(ctx, args[0]); err != nil {
			return err
		}
		p := a.printer()
		if p.IsJSON() {
			return p.JSON(map[string]any{"path": args[0], "deleted": true})
		}
		return p.ID(args[0])
	})
	root.AddCommand(list, stat, get, put, mkdir, mv, rm)
	return root
}

// workspaceFiles returns the files as a user of the workspace sees them. An
// empty user is the default one.
func workspaceFiles(ws *kibotos.Workspace, user string) *kibotos.Files {
	if user == "" {
		return ws.Files
	}
	return ws.Files.As(user)
}

// fileArgument describes one positional path of a files command.
type fileArgument struct {
	label        string
	defaultValue func([]string) string
	// normalize validates and rewrites the value given the preceding paths. It
	// runs on explicit arguments before authentication and doubles as the
	// prompt validator, so an invalid answer can be re-entered.
	normalize func(paths []string, v string) (string, error)
	// guidedOnly fields are asked only after an earlier field was prompted and
	// are never required.
	guidedOnly bool
	// optional fields with a non-empty default are filled silently.
	optional bool
	// onDefault runs with the normalized value when a prompted answer equals
	// the default, for example to confirm overwriting an existing file.
	onDefault func(ref string, paths []string, value string) error
}

func (a *App) getFileArguments() []fileArgument {
	return []fileArgument{
		{label: "Remote path"},
		{label: "Local file (- for stdout)", guidedOnly: true,
			defaultValue: func(paths []string) string {
				if name := remoteBaseName(paths[0]); name != "" {
					return "./" + name
				}
				return ""
			},
			normalize: func(paths []string, v string) (string, error) { return localDownloadPath(v, paths[0]) },
			onDefault: func(ref string, paths []string, resolved string) error {
				return a.confirmDefaultOverwrite(resolved, ref, paths[0])
			}},
	}
}

func putFileArguments(validateLocal func(string) error) []fileArgument {
	return []fileArgument{
		{label: "Local file path", normalize: func(_ []string, v string) (string, error) {
			if v == "-" {
				return v, nil
			}
			return v, validateLocal(v)
		}},
		{label: "Remote destination path", optional: true,
			defaultValue: func(paths []string) string {
				if paths[0] == "-" {
					return ""
				}
				return "./" + filepath.Base(paths[0])
			},
			normalize: func(paths []string, v string) (string, error) { return remoteUploadPath(v, paths[0]) }},
	}
}

func (a *App) fileCmd(use, short string, maxArgs int, required []fileArgument,
	validate func([]string) error, run func(context.Context, *kibotos.Workspace, []string) error,
) *cobra.Command {
	return &cobra.Command{Use: use, Short: short, Args: cobra.MaximumNArgs(maxArgs), RunE: func(cmd *cobra.Command, args []string) error {
		if flag := cmd.Flag("user"); flag != nil {
			if err := validateSessionFlags(cmd, "", flag.Value.String()); err != nil {
				return err
			}
		}
		if validate != nil {
			if err := validate(args); err != nil {
				return err
			}
		}
		return a.runFileCommand(cmd.Context(), "files "+cmd.Name(), firstArg(args), args[min(len(args), 1):], required, run)
	}}
}

// runFileCommand validates explicit paths, resolves the workspace, asks for
// the missing paths and runs the command.
func (a *App) runFileCommand(ctx context.Context, name, ref string, paths []string, required []fileArgument,
	run func(context.Context, *kibotos.Workspace, []string) error,
) error {
	paths = slices.Clone(paths)
	if !a.isInteractive() {
		if strings.TrimSpace(ref) == "" {
			return missingWorkspaceRef()
		}
		for i := len(paths); i < len(required); i++ {
			field := required[i]
			if field.guidedOnly || (field.optional && field.defaultValue != nil && field.defaultValue(paths) != "") {
				continue
			}
			return usageErrorWithHint("Supply the arguments shown by `kibo "+name+" --help`.", "%s is required", field.label)
		}
	}
	for _, path := range paths {
		if path == "" {
			return usageErrorWithHint("Pass a nonempty path.", "path arguments cannot be empty")
		}
	}
	for i := range paths {
		if i < len(required) && required[i].normalize != nil {
			value, err := required[i].normalize(paths[:i], paths[i])
			if err != nil {
				return err
			}
			paths[i] = value
		}
	}
	client, id, err := a.resolveAvailableWorkspace(ctx, ref)
	if err != nil {
		return err
	}
	prompted := false
	for i := len(paths); i < len(required); i++ {
		field := required[i]
		var defaultValue string
		if field.defaultValue != nil {
			defaultValue = field.defaultValue(paths)
		}
		if field.guidedOnly && !prompted {
			break
		}
		if field.optional && defaultValue != "" {
			value := defaultValue
			if field.normalize != nil {
				var err error
				if value, err = field.normalize(paths, value); err != nil {
					return err
				}
			}
			paths = append(paths, value)
			continue
		}
		prefix := slices.Clone(paths)
		value, err := a.prompter().Input(field.label, defaultValue, func(v string) error {
			if err := validateNonEmpty(v); err != nil {
				return err
			}
			if field.normalize != nil {
				_, err := field.normalize(prefix, v)
				return err
			}
			return nil
		})
		if err != nil {
			return err
		}
		accepted := value == defaultValue
		if field.normalize != nil {
			if value, err = field.normalize(prefix, value); err != nil {
				return err
			}
		}
		if accepted && field.onDefault != nil {
			if err := field.onDefault(ref, prefix, value); err != nil {
				return err
			}
		}
		paths = append(paths, value)
		prompted = true
	}
	return run(ctx, client.Workspaces.Ref(id), paths)
}

// remoteBaseName returns the last element of a remote file path, or "" when
// the path names a directory or the root.
func remoteBaseName(remote string) string {
	if remote == "" || strings.HasSuffix(remote, "/") {
		return ""
	}
	base := path.Base(remote)
	if base == "." || base == ".." || base == "/" || strings.ContainsAny(base, `\/`+string(filepath.Separator)) {
		return ""
	}
	return base
}

// localDownloadPath resolves the local target of a download. A directory,
// ".", or a path ending in a separator receives the remote file name, and the
// parent directory must exist. "-" means stdout.
func localDownloadPath(local, remote string) (string, error) {
	if local == "-" {
		return local, nil
	}
	info, statErr := os.Stat(local)
	if local == "." || strings.HasSuffix(local, "/") || strings.HasSuffix(local, string(filepath.Separator)) || (statErr == nil && info.IsDir()) {
		name := remoteBaseName(remote)
		if name == "" {
			return "", usageError("cannot derive a file name from remote path %q", remote)
		}
		local = filepath.Join(local, name)
	}
	return local, localParentExists(local)
}

// localParentExists checks that a file or directory can be created at local.
func localParentExists(local string) error {
	parent := "."
	if i := strings.LastIndexAny(local, "/"+string(filepath.Separator)); i > 0 {
		parent = local[:i]
	} else if i == 0 {
		parent = local[:1]
	}
	switch info, err := os.Stat(parent); {
	case errors.Is(err, fs.ErrNotExist):
		return usageError("local directory %q does not exist", parent)
	case err != nil:
		return usageError("cannot read local directory %q: %v", parent, err)
	case !info.IsDir():
		return usageError("local path %q is not a directory", parent)
	}
	return nil
}

// validateLocalFile checks that local is a file that can be uploaded.
func validateLocalFile(local string) error {
	info, err := os.Stat(local)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return usageError("local file %q does not exist", local)
	case err != nil:
		return usageError("cannot read local file %q: %v", local, err)
	case info.IsDir():
		return usageErrorWithHint("Use `kibo cp` to copy a directory.", "local path %q is a directory", local)
	case !info.Mode().IsRegular():
		return usageError("local path %q is not a regular file", local)
	}
	return nil
}

// remoteUploadPath fills in the destination file name for an upload.
func remoteUploadPath(remote, local string) (string, error) {
	dirLike := remote == "" || remote == "." || strings.HasSuffix(remote, "/")
	if local == "-" {
		if dirLike {
			return "", usageError("remote path %q needs a file name when uploading from stdin", remote)
		}
		return remote, nil
	}
	name := filepath.Base(local)
	switch {
	case remote == "" || remote == ".":
		return "./" + name, nil
	case strings.HasSuffix(remote, "/"):
		return remote + name, nil
	}
	return remote, nil
}

func validateFileMode(mode string) error {
	if mode != "" {
		if _, err := strconv.ParseUint(mode, 8, 12); err != nil {
			return usageErrorWithHint("Pass octal permissions such as 0644 or 0755.", "invalid --mode")
		}
	}
	return nil
}

// The special permission bits as Linux and as package fs know them.
var specialModes = []struct {
	bit  uint32
	mode fs.FileMode
}{{04000, fs.ModeSetuid}, {02000, fs.ModeSetgid}, {01000, fs.ModeSticky}}

// fileMode converts a valid --mode. It returns 0 for an empty one.
func fileMode(octal string) fs.FileMode {
	bits, _ := strconv.ParseUint(octal, 8, 12)
	mode := fs.FileMode(bits) & fs.ModePerm
	for _, special := range specialModes {
		if uint32(bits)&special.bit != 0 {
			mode |= special.mode
		}
	}
	return mode
}

func formatFileMode(mode fs.FileMode) string {
	bits := uint32(mode.Perm())
	for _, special := range specialModes {
		if mode&special.mode != 0 {
			bits |= special.bit
		}
	}
	return fmt.Sprintf("%04o", bits)
}

// byteRange is a valid --range. The end is inclusive; -1 stands for a missing
// number.
type byteRange struct{ start, end int64 }

func parseByteRange(value string) (*byteRange, error) {
	if value == "" {
		return nil, nil
	}
	invalid := usageErrorWithHint("Pass a byte range such as bytes=0-1023.", "invalid --range")
	unit, ranges, ok := strings.Cut(value, "=")
	start, end, found := strings.Cut(strings.TrimSpace(ranges), "-")
	if !ok || !strings.EqualFold(unit, "bytes") || !found || start+end == "" {
		return nil, invalid
	}
	if strings.Contains(ranges, ",") {
		return nil, usageErrorWithHint("Run `kibo files get` once for every range.", "--range takes one range")
	}
	parsed := byteRange{-1, -1}
	for _, part := range []struct {
		raw  string
		dest *int64
	}{{start, &parsed.start}, {end, &parsed.end}} {
		if part.raw == "" {
			continue
		}
		n, err := strconv.ParseUint(part.raw, 10, 63)
		if err != nil {
			return nil, invalid
		}
		*part.dest = int64(n)
	}
	if parsed.start >= 0 && parsed.end >= 0 && parsed.end < parsed.start {
		return nil, invalid
	}
	return &parsed, nil
}

// fileEntry is a file in JSON output.
type fileEntry struct {
	Path       string     `json:"path"`
	Name       string     `json:"name"`
	Type       string     `json:"type"`
	Mode       string     `json:"mode"`
	SizeBytes  int64      `json:"size_bytes"`
	ModifiedAt *time.Time `json:"modified_at"`
}

func viewFile(info *kibotos.FileInfo) fileEntry {
	entry := fileEntry{Path: info.Path, Name: info.Name, Type: string(info.Type), Mode: formatFileMode(info.Mode), SizeBytes: info.Size}
	if !info.ModTime.IsZero() {
		entry.ModifiedAt = &info.ModTime
	}
	return entry
}

func (a *App) renderFile(info *kibotos.FileInfo, err error) error {
	if err != nil {
		return err
	}
	p := a.printer()
	entry := viewFile(info)
	if p.IsJSON() {
		return p.JSON(entry)
	}
	if p.IsQuiet() {
		return p.ID(entry.Path)
	}
	return p.Details([]output.KV{
		{Key: "Path", Value: entry.Path}, {Key: "Type", Value: entry.Type},
		{Key: "Mode", Value: entry.Mode}, {Key: "Bytes", Value: fmt.Sprint(entry.SizeBytes)},
		{Key: "Modified", Value: output.FormatTimePtr(entry.ModifiedAt)},
	})
}
