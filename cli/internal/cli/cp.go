package cli

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

const copyExample = "Use exactly one workspace:path operand, for example `kibo cp ./report.txt dev:/data/` or `kibo cp dev:/data/report.txt .`."

const copyWorkspaceHint = "Name the workspace before the colon, for example `kibo cp ./a dev:/x`."

// copyPlan is the parsed direction and operands of a cp invocation. Empty
// fields were omitted by the caller and are filled in by defaults or prompts.
type copyPlan struct {
	Upload             bool
	Ref, Remote, Local string
}

type copyOptions struct {
	uploadOptions
	user string
}

func planCopy(args []string) (copyPlan, error) {
	switch len(args) {
	case 0:
		return copyPlan{}, usageErrorWithHint(copyExample, "cp requires a source and a destination")
	case 1, 2:
	default:
		return copyPlan{}, usageErrorWithHint(copyExample, "cp takes at most a source and a destination")
	}
	srcRef, srcPath, srcRemote := splitCopyOperand(args[0])
	var plan copyPlan
	switch {
	case len(args) == 1 && srcRemote:
		plan = copyPlan{Ref: srcRef, Remote: srcPath}
	case len(args) == 1:
		plan = copyPlan{Upload: true, Local: srcPath}
	default:
		dstRef, dstPath, dstRemote := splitCopyOperand(args[1])
		if srcRemote == dstRemote {
			return copyPlan{}, usageErrorWithHint(copyExample, "cp requires one local path and one workspace:path")
		}
		if srcRemote {
			plan = copyPlan{Ref: srcRef, Remote: srcPath, Local: dstPath}
		} else {
			plan = copyPlan{Upload: true, Ref: dstRef, Remote: dstPath, Local: srcPath}
		}
	}
	if plan.Local == "" && (plan.Upload || len(args) == 2) {
		return copyPlan{}, usageErrorWithHint(copyExample, "cp requires a nonempty local path")
	}
	return plan, nil
}

func (a *App) newCopyCmd() *cobra.Command {
	var opts copyOptions
	cmd := &cobra.Command{
		Use:   "cp [src] [dst]",
		Short: "Copy files between your local machine and a workspace",
		Long: "Copy a file or a directory between your local machine and a workspace.\n\n" +
			"A directory is copied with everything in it. If the destination is an existing directory, the copy is placed inside it; a source that ends in /. copies only what is in the directory. Permissions and symbolic links are kept.\n" +
			"Use - to read one file from stdin or to write one to stdout.",
		Example: "  kibo cp\n  kibo cp ./report.txt dev:/data/\n  kibo cp ./src dev:/app\n  kibo cp dev:/data/report.txt -\n  tar -cz . | kibo cp - dev:/data/src.tar.gz",
		Args:    cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateNonEmptyFlag(cmd, "user", opts.user); err != nil {
				return err
			}
			if err := validateFileMode(opts.mode); err != nil {
				return err
			}
			if len(args) == 0 {
				if !a.isInteractive() {
					return usageErrorWithHint(copyExample, "cp requires a source and a destination")
				}
				return a.copyGuided(cmd, opts)
			}
			plan, err := planCopy(args)
			if err != nil {
				return err
			}
			if plan.Upload {
				return a.copyUpload(cmd, plan, len(args) == 1, opts)
			}
			if cmd.Flags().Changed("mode") || cmd.Flags().Changed("create-only") {
				return usageErrorWithHint("Use --mode or --create-only when copying to a workspace.", "--mode and --create-only are upload options")
			}
			return a.copyDownload(cmd, plan, opts.user)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.user, "user", "", "Workspace user for permissions and relative paths")
	f.StringVar(&opts.mode, "mode", "", "Octal permissions of uploaded files, for example 0644 (default: as the local file)")
	f.BoolVar(&opts.createOnly, "create-only", false, "Fail if the upload destination exists")
	return cmd
}

// copyWorkspace resolves the workspace of a cp operand. A missing reference
// opens a picker of available workspaces in a terminal and a hint otherwise.
func (a *App) copyWorkspace(ctx context.Context, ref string, lone bool) (*kibotos.Client, string, error) {
	if strings.TrimSpace(ref) == "" && !a.isInteractive() {
		if lone {
			return nil, "", usageErrorWithHint(copyExample, "cp requires a source and a destination")
		}
		return nil, "", usageErrorWithHint(copyWorkspaceHint, "cp needs a workspace name before the colon")
	}
	client, id, _, err := a.resolveCommandWorkspace(withStartHint(ctx), ref, isAvailableWorkspace, "no available workspaces found", "Select an available workspace:")
	return client, id, err
}

func (a *App) copyUpload(cmd *cobra.Command, plan copyPlan, lone bool, opts copyOptions) error {
	if plan.Local != "-" {
		if err := validateLocalSource(plan.Local); err != nil {
			return err
		}
	} else if _, err := remoteUploadPath(plan.Remote, "-"); err != nil {
		return err
	}
	if lone && copiesContents(plan.Local) {
		// `kibo cp .` keeps the name of the directory.
		if dir, err := filepath.Abs(plan.Local); err == nil {
			plan.Local = dir
		}
	}
	client, id, err := a.copyWorkspace(cmd.Context(), plan.Ref, lone)
	if err != nil {
		return err
	}
	return a.copyToWorkspace(cmd.Context(), client.Workspaces.Ref(id), plan.Local, plan.Remote, opts)
}

// copyToWorkspace uploads a file, a directory, or stdin for "-".
func (a *App) copyToWorkspace(ctx context.Context, ws *kibotos.Workspace, local, remote string, opts copyOptions) error {
	files := workspaceFiles(ws, opts.user)
	if local == "-" {
		return a.uploadFile(ctx, files, "-", remote, opts.uploadOptions)
	}
	contents := copiesContents(local)
	// The name of a link stays, but what it points to is copied.
	name := filepath.Base(local)
	source, err := filepath.EvalSymlinks(local)
	if err != nil {
		return err
	}
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	exists := false
	switch {
	case contents:
		if remote = orDefaultRef(remote, "."); opts.createOnly {
			_, err := files.Stat(ctx, remote)
			if exists = err == nil; err != nil && !kibotos.IsNotFound(err) {
				return err
			}
		}
	case remote == "" || remote == "." || strings.HasSuffix(remote, "/"):
		if remote, err = remoteUploadPath(remote, name); err != nil {
			return err
		}
	default:
		target, err := statTarget(ctx, files, remote)
		switch {
		case kibotos.IsNotFound(err):
		case err != nil:
			return err
		case target.IsDir():
			remote = path.Join(remote, name)
		default:
			exists = true
		}
	}
	if !info.IsDir() {
		return a.uploadFile(ctx, files, source, remote, opts.uploadOptions, info.Mode().Perm())
	}
	if exists {
		return &CLIError{ExitCode: ExitError, Code: "already_exists",
			Message: fmt.Sprintf("cannot copy a directory to %q: it already exists", remote)}
	}
	return a.uploadTree(ctx, ws, opts.user, source, remote, opts.uploadOptions)
}

// copiesContents reports whether a directory operand means what is in the
// directory rather than the directory itself.
func copiesContents(operand string) bool {
	operand = filepath.ToSlash(operand)
	return operand == "." || operand == "/" || operand == ".." || strings.HasSuffix(operand, "/.") || strings.HasSuffix(operand, "/..")
}

// validateLocalSource checks that local is a file or directory.
func validateLocalSource(local string) error {
	if info, err := os.Stat(local); err == nil && info.IsDir() {
		return nil
	}
	return validateLocalFile(local)
}

func (a *App) copyDownload(cmd *cobra.Command, plan copyPlan, user string) error {
	remote, local := plan.Remote, plan.Local
	if local == "-" && a.printer().IsJSON() {
		return usageErrorWithHint("Pass a local destination file to use --json.", "cp cannot combine JSON output with a stdout download")
	}
	if strings.TrimSpace(remote) == "" {
		if !a.isInteractive() {
			return usageErrorWithHint(copyExample, "remote path is required")
		}
	} else if err := a.checkDownloadTarget(&local, plan.Ref, remote); err != nil {
		return err
	}
	client, id, err := a.copyWorkspace(cmd.Context(), plan.Ref, false)
	if err != nil {
		return err
	}
	if strings.TrimSpace(remote) == "" {
		if remote, err = a.prompter().Input("Remote path", "", validateNonEmpty); err != nil {
			return err
		}
		if err := a.checkDownloadTarget(&local, plan.Ref, remote); err != nil {
			return err
		}
	}
	return a.copyFromWorkspace(cmd.Context(), client.Workspaces.Ref(id), remote, local, plan.Local == "", user)
}

// copyFromWorkspace downloads a file or a directory to an exact local path, or
// a file to stdout for "-". A defaulted path was not typed by the user.
func (a *App) copyFromWorkspace(ctx context.Context, ws *kibotos.Workspace, remote, local string, defaulted bool, user string) error {
	files := workspaceFiles(ws, user)
	info, err := statTarget(ctx, files, remote)
	if err != nil {
		return err
	}
	localInfo, statErr := os.Stat(local)
	localDir := local != "-" && statErr == nil && localInfo.IsDir()
	if !info.IsDir() {
		if localDir {
			local = filepath.Join(local, path.Base(info.Path))
		}
		return a.downloadFile(ctx, files, remote, local, "", info.Mode.Perm()|0o400)
	}
	switch {
	case local == "-":
		return usageErrorWithHint(fmt.Sprintf("Use `kibo exec %s -- tar -cf - %s` to stream a directory.", ws.ID, shellJoin([]string{remote})),
			"remote path %q is a directory and cannot go to stdout", remote)
	case statErr == nil && !localDir:
		return usageError("cannot copy a directory to %q: it is a file", local)
	case localDir && defaulted && !a.flagYes:
		if !a.isInteractive() {
			return usageErrorWithHint("Pass a destination, or pass --yes to copy into it.", "local directory %q already exists", local)
		}
		ok, err := a.confirmDestructive(fmt.Sprintf("Local directory %q exists. Copy into it and overwrite its files?", local))
		if err != nil {
			return err
		}
		if !ok {
			return prompt.ErrCancelled
		}
	}
	return a.downloadTree(ctx, files, info.Path, local)
}

// checkDownloadTarget fills in the default local target and resolves it. A
// defaulted target that already exists needs confirmation; an explicit one
// overwrites without a question.
func (a *App) checkDownloadTarget(local *string, ref, remote string) error {
	contents := copiesContents(remote)
	name := strings.TrimRight(remote, "/")
	if *local != "" {
		if contents && *local != "-" {
			return localParentExists(strings.TrimRight(*local, "/"))
		}
		resolved, err := localDownloadPath(*local, name)
		if err != nil {
			return err
		}
		*local = resolved
		return nil
	}
	base := remoteBaseName(name)
	if contents || base == "" {
		return usageErrorWithHint(copyExample, "cannot derive a local name from remote path %q", remote)
	}
	*local = "./" + base
	return a.confirmDefaultOverwrite(*local, ref, remote)
}

// confirmDefaultOverwrite guards a download whose local path was defaulted
// rather than typed: an existing file is replaced only after a terminal
// answer or --yes. Non-interactive runs without --yes fail before any HTTP.
func (a *App) confirmDefaultOverwrite(local, ref, remote string) error {
	if local == "-" {
		return nil
	}
	if info, err := os.Lstat(local); err != nil || info.IsDir() {
		return nil
	}
	if a.flagYes {
		return nil
	}
	if !a.isInteractive() {
		if ref == "" {
			ref = "<workspace>"
		}
		return usageErrorWithHint(
			fmt.Sprintf("Pass a destination, for example `kibo cp %s:%s %s.new`, or pass --yes to overwrite.", ref, remote, local),
			"local file %q already exists", local)
	}
	ok, err := a.confirmDestructive(fmt.Sprintf("Overwrite local file %q?", local))
	if err != nil {
		return err
	}
	if !ok {
		return prompt.ErrCancelled
	}
	return nil
}

// copyGuided asks for the direction, then runs the files put or get questions.
func (a *App) copyGuided(cmd *cobra.Command, opts copyOptions) error {
	choice, err := a.prompter().Select("What do you want to copy?", "Copy", []prompt.Option{
		{Value: "upload", Label: "Upload a local file or directory to a workspace"},
		{Value: "download", Label: "Download a workspace file or directory to this machine"},
	}, 0)
	if err != nil {
		return err
	}
	if choice.Value == "upload" {
		return a.runFileCommand(cmd.Context(), "files put", "", nil, putFileArguments(validateLocalSource), func(ctx context.Context, ws *kibotos.Workspace, paths []string) error {
			return a.copyToWorkspace(ctx, ws, paths[0], paths[1], opts)
		})
	}
	if cmd.Flags().Changed("mode") || cmd.Flags().Changed("create-only") {
		return usageErrorWithHint("Use --mode or --create-only when copying to a workspace.", "--mode and --create-only are upload options")
	}
	return a.runFileCommand(cmd.Context(), "files get", "", nil, a.getFileArguments(), func(ctx context.Context, ws *kibotos.Workspace, paths []string) error {
		return a.copyFromWorkspace(ctx, ws, paths[0], paths[1], false, opts.user)
	})
}

func splitCopyOperand(operand string) (ref, file string, remote bool) {
	prefix, suffix, found := strings.Cut(operand, ":")
	if !found || strings.ContainsAny(prefix, "/\\") {
		return "", operand, false
	}
	if len(prefix) == 1 && (prefix[0] >= 'A' && prefix[0] <= 'Z' || prefix[0] >= 'a' && prefix[0] <= 'z') &&
		(strings.HasPrefix(suffix, "/") || strings.HasPrefix(suffix, "\\")) {
		return "", operand, false
	}
	return prefix, suffix, true
}
