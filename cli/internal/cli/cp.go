package cli

import (
	"context"
	"fmt"
	"os"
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
	var write kibotos.WriteFileOptions
	cmd := &cobra.Command{
		Use:     "cp [src] [dst]",
		Short:   "Copy a file between your local machine and a workspace",
		Example: "  kibo cp\n  kibo cp ./report.txt\n  kibo cp ./report.txt dev:/data/\n  kibo cp dev:/data/report.txt -",
		Args:    cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateNonEmptyFlag(cmd, "user", write.User); err != nil {
				return err
			}
			if err := validateFileMode(write.Mode); err != nil {
				return err
			}
			if len(args) == 0 {
				if !a.isInteractive() {
					return usageErrorWithHint(copyExample, "cp requires a source and a destination")
				}
				return a.copyGuided(cmd, &write)
			}
			plan, err := planCopy(args)
			if err != nil {
				return err
			}
			if plan.Upload {
				return a.copyUpload(cmd, plan, len(args) == 1, &write)
			}
			if cmd.Flags().Changed("mode") || cmd.Flags().Changed("create-only") {
				return usageErrorWithHint("Use --mode or --create-only when copying to a workspace.", "--mode and --create-only are upload options")
			}
			return a.copyDownload(cmd, plan, write.User)
		},
	}
	f := cmd.Flags()
	f.StringVar(&write.User, "user", "", "Workspace user for permissions and relative paths")
	f.StringVar(&write.Mode, "mode", "", "Octal permissions for uploads, for example 0644")
	f.BoolVar(&write.CreateOnly, "create-only", false, "Fail if the upload destination exists")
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

func (a *App) copyUpload(cmd *cobra.Command, plan copyPlan, lone bool, write *kibotos.WriteFileOptions) error {
	if plan.Local == "-" {
		return usageErrorWithHint("Pass a local file or use `kibo files put` to upload from stdin.", "cp uploads require a local file")
	}
	if err := validateLocalUpload(plan.Local); err != nil {
		return err
	}
	remote, err := remoteUploadPath(plan.Remote, plan.Local)
	if err != nil {
		return err
	}
	client, id, err := a.copyWorkspace(cmd.Context(), plan.Ref, lone)
	if err != nil {
		return err
	}
	return a.uploadFile(cmd.Context(), client.Workspaces, id, plan.Local, remote, *write)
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
	return a.downloadFile(cmd.Context(), client.Workspaces, id, remote, local, kibotos.ReadFileOptions{User: user})
}

// checkDownloadTarget fills in the default local target and resolves it. A
// defaulted target that already exists needs confirmation; an explicit one
// overwrites without a question.
func (a *App) checkDownloadTarget(local *string, ref, remote string) error {
	defaulted := *local == ""
	if defaulted {
		name := remoteBaseName(remote)
		if name == "" {
			return usageError("cannot derive a file name from remote path %q", remote)
		}
		*local = "./" + name
	}
	resolved, err := localDownloadPath(*local, remote)
	if err != nil {
		return err
	}
	*local = resolved
	if defaulted {
		return a.confirmDefaultOverwrite(resolved, ref, remote)
	}
	return nil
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
func (a *App) copyGuided(cmd *cobra.Command, write *kibotos.WriteFileOptions) error {
	choice, err := a.prompter().Select("What do you want to copy?", "Copy", []prompt.Option{
		{Value: "upload", Label: "Upload a local file to a workspace"},
		{Value: "download", Label: "Download a workspace file to this machine"},
	}, 0)
	if err != nil {
		return err
	}
	if choice.Value == "upload" {
		return a.runFileCommand(cmd.Context(), "put", "", nil, putFileArguments(), func(ctx context.Context, service *kibotos.WorkspacesService, id string, paths []string) error {
			return a.uploadFile(ctx, service, id, paths[0], paths[1], *write)
		})
	}
	if cmd.Flags().Changed("mode") || cmd.Flags().Changed("create-only") {
		return usageErrorWithHint("Use --mode or --create-only when copying to a workspace.", "--mode and --create-only are upload options")
	}
	return a.runFileCommand(cmd.Context(), "get", "", nil, a.getFileArguments(), func(ctx context.Context, service *kibotos.WorkspacesService, id string, paths []string) error {
		return a.downloadFile(ctx, service, id, paths[0], paths[1], kibotos.ReadFileOptions{User: write.User})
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
