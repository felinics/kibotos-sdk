package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

// buildEnds are the statuses a build does not leave.
var buildEnds = []kibotos.BuildStatus{kibotos.BuildStatusSucceeded, kibotos.BuildStatusFailed, kibotos.BuildStatusCanceled}

var buildStatuses = append([]kibotos.BuildStatus{
	kibotos.BuildStatusPreparing, kibotos.BuildStatusAwaitingStart, kibotos.BuildStatusBuilding,
	kibotos.BuildStatusPublishing, kibotos.BuildStatusRegistering,
}, buildEnds...)

// packFormat describes the image of a Pack.
const packFormat = `The image holds only the files of the Pack, and labels that describe it:

  FROM scratch
  COPY bin/ /bin/
  LABEL app.kibotos.pack.schema=v1 app.kibotos.pack.mount=tools app.kibotos.pack.path=bin

schema is always v1. mount is the name of the directory the Pack is mounted at, the same in every
revision. path is optional and lists the directories of the image that are added to PATH, separated
by commas.`

func (a *App) newBuildCmd(kind *catalogKind, revision bool) *cobra.Command {
	var flags buildFlags
	group := "kibo " + kind.command
	thing := "an organization " + kind.noun
	const long = `Kibotos builds the image in a workspace of your organization, so you need neither Docker nor Linux.
The path is a directory with a Containerfile or Dockerfile (default: the current one), a tar file,
or - for a tar file on stdin. What a .dockerignore file names is not sent. With --image, an
existing image is converted instead.

The log goes to stderr while the build runs. After Ctrl-C the build continues, unless it had not
started yet; follow it with ` + "`kibo build logs -f <build>` or end it with `kibo build cancel <build>`."
	about := long
	if kind == packKind {
		about = packFormat + "\n\n" + long
	}
	cmd := &cobra.Command{Use: "build [path]", Args: cobra.MaximumNArgs(1),
		Short: "Build " + thing + " from a Containerfile or an image",
		Long:  "Build " + thing + " and register its first revision.\n\n" + about,
		Example: "  " + group + " build\n  " + group + " build ./app --display-name App --description 'Runs my app' --no-input --json\n  " +
			group + " build --image " + kind.exampleImage + "\n  NPM_TOKEN=... " + group + " build . --secret NPM_TOKEN --build-arg VERSION=2"}
	if revision {
		cmd.Use, cmd.Args = "build ["+kind.command+"_id] [path]", cobra.MaximumNArgs(2)
		cmd.Short = "Build a revision of " + thing + " from a Containerfile or an image"
		cmd.Long = "Build a revision of " + thing + ". Workspaces that name no revision use the one with the tag\n`latest`, so pass --tag latest to make the new one the default.\n\n" + about
		cmd.Example = "  " + group + " revision build " + kind.exampleID + "\n  " + group + " revision build " + kind.exampleID + " ./app --tag latest --no-input --json\n  " +
			group + " revision build " + kind.exampleID + " --image ghcr.io/acme/image:2 --registry-login registry=ghcr.io,username=acme,env=GHCR_TOKEN"
	}
	flags.register(cmd, kind, revision)
	addTemplateWriteFlags(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		source := args
		if revision {
			source = args[min(len(args), 1):]
			args = args[:min(len(args), 1)]
		}
		if len(source) > 0 && source[0] == "" {
			return usageErrorWithHint("Pass a directory, a tar file, or - for stdin.", "the path cannot be empty")
		}
		plan, err := flags.plan(a, cmd, kind, firstArg(source))
		if err != nil {
			return err
		}
		if err := a.checkOrgFlag(); err != nil {
			return err
		}
		var client *kibotos.Client
		if revision {
			var targets []string
			if client, targets, err = (&catalogTarget{kind: kind}).resolve(a, cmd, args, kind.title+" ID"); err != nil {
				return err
			}
			plan.request.RevisionOf = targets[0]
		} else {
			if plan.name == "" && flags.displayName == "" && !a.isInteractive() {
				return missingFlagError("--display-name", "Pass --display-name with the name of the new "+kind.noun+".")
			}
			if err := a.askNames(cmd, &plan.request.DisplayName, &plan.request.Description, plan.name); err != nil {
				return err
			}
			if client, _, err = a.requireClient(); err != nil {
				return err
			}
		}
		return a.runBuild(cmd.Context(), client, kind, plan, flags.noWait, templateWriteOptions(cmd))
	}
	return cmd
}

// runBuild creates the build, starts it and follows it to the end.
func (a *App) runBuild(ctx context.Context, client *kibotos.Client, kind *catalogKind, plan *buildPlan, noWait bool, opts []kibotos.RequestOption) error {
	p := a.printer()
	build, err := client.Builds.Create(ctx, plan.request, opts...)
	if err != nil {
		return err
	}
	p.Statusf("Created build %s in %s.", build.ID, build.Zone)
	started, err := a.startBuild(ctx, client, plan, build.ID)
	if err != nil {
		return a.abandonBuild(ctx, client, build, err)
	}
	build = started
	if noWait {
		p.Hintf("Follow it with `kibo build logs -f %s`.", build.ID)
		return a.renderBuild(build)
	}
	if build, err = a.followBuild(ctx, client, build); err != nil {
		return err
	}
	if err := buildError(build); err != nil {
		return err
	}
	result := build.Result
	switch {
	case p.IsJSON():
		return p.JSON(build)
	case p.IsQuiet() && plan.request.RevisionOf != "":
		return p.ID(result.Revision)
	case p.IsQuiet():
		return p.ID(result.ID)
	}
	items := []output.KV{{Key: kind.title, Value: result.ID}, {Key: "Revision", Value: result.Revision}}
	if len(build.Tags) > 0 {
		items = append(items, output.KV{Key: "Tags", Value: strings.Join(build.Tags, ", ")})
	}
	if err := p.Details(append(items, output.KV{Key: "Zone", Value: build.Zone}, output.KV{Key: "Build", Value: build.ID})); err != nil {
		return err
	}
	switch {
	case plan.request.RevisionOf != "" && !slices.Contains(build.Tags, "latest"):
		p.Hintf("Make it the default with `kibo %s tag set %s latest %s`.", kind.command, result.ID, result.Revision)
	case kind == packKind:
		p.Hintf("Mount it in a new workspace with `kibo ws create --pack %s`.", result.ID)
	default:
		p.Hintf("Create a workspace with `kibo ws create -t %s`.", result.ID)
	}
	return nil
}

// startBuild sends the source of a build, unless it is an image, and starts it.
func (a *App) startBuild(ctx context.Context, client *kibotos.Client, plan *buildPlan, id string) (*kibotos.Build, error) {
	if plan.request.Source.Type == kibotos.BuildSourceTypeArchive {
		if err := a.sendSource(ctx, client, plan, id); err != nil {
			return nil, err
		}
	}
	stop := a.printer().StartSpinner("Starting the build...")
	defer stop("", false)
	return client.Builds.Start(ctx, id, plan.start)
}

// sendSource uploads the source of a build.
func (a *App) sendSource(ctx context.Context, client *kibotos.Client, plan *buildPlan, id string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // ends the goroutine that reads the directory
	archive, err := plan.open(ctx, a)
	if err != nil {
		return err
	}
	defer archive.Close()
	from := plan.archive
	switch {
	case from == "-":
		from = "stdin"
	case from == "" && filepath.Clean(plan.dir) == ".":
		from = "the current directory"
	case from == "":
		from = plan.dir
	}
	stop := a.printer().StartSpinner("Sending " + from + "...")
	defer stop("", false)
	counted := &countingReader{Reader: archive}
	if err := client.Builds.Upload(ctx, id, counted); err != nil {
		return err
	}
	stop("Sent "+formatBytes(counted.n)+" from "+from+".", true)
	return nil
}

// abandonBuild cancels a build that could not be started. If the build itself
// had ended, that is the error to report.
func (a *App) abandonBuild(ctx context.Context, client *kibotos.Client, build *kibotos.Build, cause error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if current, err := client.Builds.Get(ctx, build.ID); err == nil && slices.Contains(buildEnds, current.Status) {
		if err := buildError(current); err != nil {
			return err
		}
	}
	hint := fmt.Sprintf("Build %s was canceled.", build.ID)
	if _, err := client.Builds.Cancel(ctx, build.ID); err != nil {
		hint = fmt.Sprintf("Cancel the build with `kibo build cancel %s`.", build.ID)
	}
	return &errorWithHint{Err: cause, Hint: hint, Resource: buildSnapshot(build)}
}

// followBuild shows the log until the build has ended.
func (a *App) followBuild(ctx context.Context, client *kibotos.Client, build *kibotos.Build) (*kibotos.Build, error) {
	var err error
	if a.printer().IsQuiet() {
		build, err = client.Builds.Wait(ctx, build.ID, buildEnds...)
	} else if err = client.Builds.FollowLogs(ctx, build.ID, a.stderr); err == nil {
		build, err = client.Builds.Get(ctx, build.ID)
	}
	if kibotos.IsPermissionDenied(err) {
		return nil, &errorWithHint{Err: err, Resource: buildSnapshot(build),
			Hint: fmt.Sprintf("Build %s continues in Kibotos, but this key cannot read it. Waiting for a build and reading its log need the scope %ss:read.", build.ID, build.Kind)}
	}
	if err != nil {
		return nil, &errorWithHint{Err: err, Resource: buildSnapshot(build),
			Hint: fmt.Sprintf("Build %s continues in Kibotos. Follow it with `kibo build logs -f %s` or cancel it with `kibo build cancel %s`.", build.ID, build.ID, build.ID)}
	}
	return build, nil
}

func buildSnapshot(build *kibotos.Build) *kibotos.ResourceSnapshot {
	if build == nil {
		return nil
	}
	resource := &kibotos.ResourceSnapshot{Kind: kibotos.ResourceKindBuild, ID: build.ID, Status: string(build.Status), Zone: build.Zone}
	if f := build.Failure; f != nil {
		resource.Failure = &kibotos.Failure{Code: string(f.Code), Message: f.Message, Retryable: f.Retryable}
	}
	return resource
}

// buildError returns why a build that has ended did not succeed.
func buildError(build *kibotos.Build) error {
	switch build.Status {
	case kibotos.BuildStatusFailed, kibotos.BuildStatusCanceled:
		return &kibotos.BuildError{Build: build}
	}
	return nil
}

// buildErrorDetail describes a build that failed or was canceled.
func buildErrorDetail(build *kibotos.Build) jsonErrorDetail {
	d := jsonErrorDetail{ExitCode: ExitError, Resource: toJSONResource(buildSnapshot(build))}
	if build.Failure == nil {
		d.Code, d.Message = "build_canceled", fmt.Sprintf("build %s was canceled", build.ID)
		return d
	}
	d.Code, d.Message, d.Retryable = string(build.Failure.Code), build.Failure.Message, build.Failure.Retryable
	d.humanMessage = fmt.Sprintf("Build %s failed: %s", build.ID, build.Failure.Message)
	d.Hint = buildFailureHint(build)
	return d
}

func buildFailureHint(build *kibotos.Build) string {
	kind := "template"
	if build.Kind == kibotos.BuildKindPack {
		kind = "pack"
	}
	logs := fmt.Sprintf("Read the log with `kibo build logs %s`", build.ID)
	switch build.Failure.Code {
	case kibotos.BuildFailureCodeSourceInvalid:
		return "Send a directory, or a tar file that is plain or compressed with gzip, xz or zstd. If it is too large, name what the build does not need in a .dockerignore file."
	case kibotos.BuildFailureCodeStartTimeout:
		return "The build was not started in time. Run the command again."
	case kibotos.BuildFailureCodeBuildFailed:
		if build.Source.Type == kibotos.BuildSourceTypeImage {
			return logs + ". Check the image reference, and pass --registry-login for a private registry."
		}
		return logs + ", fix the Containerfile and build again. Images from a private registry need --registry-login."
	case kibotos.BuildFailureCodeBuildTimeout:
		return logs + ". Make the build shorter, or give it more resources with --builder-vcpus and --builder-memory."
	case kibotos.BuildFailureCodeImageInvalid:
		if kind == "template" {
			return logs + ". An image that runs as root needs another USER, or --add-user."
		}
		return logs + ". A Pack image needs the " + packLabels + "; see `kibo pack build --help`."
	case kibotos.BuildFailureCodeRegistrationRejected:
		if of := deref(build.RevisionOf); of != "" {
			return fmt.Sprintf("Check that it still exists with `kibo %s get %s`.", kind, of)
		}
		return logs + "."
	case kibotos.BuildFailureCodeQuotaExceeded:
		return "A build runs in a workspace that counts against the limits of the organization. Delete workspaces you no longer need, or ask for a smaller one with --builder-vcpus, --builder-memory and --builder-disk."
	case kibotos.BuildFailureCodeCapacityUnavailable:
		if build.RevisionOf != nil {
			return fmt.Sprintf("Zone %s is out of capacity. Build again later.", build.Zone)
		}
		return fmt.Sprintf("Zone %s is out of capacity. Build again later, or in another zone with `--zone` (see `kibo zone list`).", build.Zone)
	case kibotos.BuildFailureCodePlatformError:
		return "Kibotos failed, not your build. Build again in a few minutes."
	}
	if build.Failure.Retryable {
		return retryableHint
	}
	return logs + "."
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	value, units := float64(n)/unit, "KMGT"
	i := 0
	for ; value >= unit && i < len(units)-1; i++ {
		value /= unit
	}
	return fmt.Sprintf("%.1f %ciB", value, units[i])
}

func (a *App) newBuildsCmd() *cobra.Command {
	root := &cobra.Command{Use: "build", Aliases: []string{"builds"}, Short: "Follow and cancel builds of templates and Packs",
		Long: "Follow and cancel builds of templates and Packs.\nStart one with `kibo template build` or `kibo pack build`."}
	root.AddCommand(a.newBuildListCmd(), a.newBuildGetCmd(), a.newBuildLogsCmd(), a.newBuildCancelCmd())
	return root
}

func (a *App) newBuildListCmd() *cobra.Command {
	var req kibotos.ListBuildsRequest
	var kind, status string
	cmd := &cobra.Command{Use: "list", Short: "List builds zone by zone, the oldest first", Args: cobra.NoArgs,
		Example: "  kibo build list\n  kibo build list --kind template --status failed --json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			flags := cmd.Flags()
			req.Kind, req.Status = kibotos.BuildKind(kind), kibotos.BuildStatus(status)
			if flags.Changed("kind") && req.Kind != kibotos.BuildKindTemplate && req.Kind != kibotos.BuildKindPack {
				return usageErrorWithHint("Pass --kind template or --kind pack.", "invalid --kind %q", kind)
			}
			if flags.Changed("status") && !slices.Contains(buildStatuses, req.Status) {
				names := make([]string, len(buildStatuses))
				for i, s := range buildStatuses {
					names[i] = string(s)
				}
				return usageErrorWithHint("Use one of "+strings.Join(names, ", ")+".", "invalid --status %q", status)
			}
			if err := validateNonEmptyFlag(cmd, "zone", req.Zone); err != nil {
				return err
			}
			if err := validatePageLimit(cmd, req.Limit); err != nil {
				return err
			}
			client, _, err := a.requireClient()
			if err != nil {
				return err
			}
			page, err := readPages(cmd, client.Builds.Pages(cmd.Context(), req))
			if err != nil {
				return err
			}
			p := a.printer()
			if p.IsJSON() {
				return p.JSON(page)
			}
			a.warnUnavailableZones("builds", page.UnavailableZones)
			ids := make([]string, 0, len(page.Data))
			rows := make([][]string, 0, len(page.Data))
			for _, b := range page.Data {
				ids = append(ids, b.ID)
				rows = append(rows, []string{b.ID, string(b.Kind), buildName(&b), p.FormatStatus(string(b.Status)), b.Zone, output.FormatTime(b.CreatedAt)})
			}
			switch {
			case p.IsQuiet():
				return p.IDs(ids)
			case len(rows) == 0:
				_, err := fmt.Fprintln(p.Out, "No builds found.")
				return err
			}
			return p.Table([]string{"ID", "KIND", "NAME", "STATUS", "ZONE", "CREATED"}, rows)
		},
	}
	f := cmd.Flags()
	f.StringVar(&kind, "kind", "", "Filter by kind: template or pack")
	f.StringVar(&status, "status", "", "Filter by status, for example building or failed")
	f.StringVarP(&req.Zone, "zone", "z", "", "Filter by zone")
	f.IntVar(&req.Limit, "limit", 0, "Maximum items per page (1–100)")
	f.StringVar(&req.PageToken, "page-token", "", "Fetch one page using this cursor")
	return cmd
}

// buildName says what a build is for: the name of something new, or what gets
// a new revision.
func buildName(b *kibotos.Build) string {
	if name := deref(b.DisplayName); name != "" {
		return name
	}
	return output.EmptyDash(deref(b.RevisionOf))
}

// resolveBuild returns the ID of the build in args, or asks for one. eligible
// limits the picker.
func (a *App) resolveBuild(cmd *cobra.Command, args []string, title string, eligible func(*kibotos.Build) bool) (*kibotos.Client, string, error) {
	id := strings.TrimSpace(firstArg(args))
	if id == "" && (len(args) > 0 || !a.isInteractive()) {
		return nil, "", usageErrorWithHint("Pass a build ID (see `kibo build list`).", "build ID is required")
	}
	client, _, err := a.requireClient()
	if err != nil || id != "" {
		return client, id, err
	}
	page, err := collectPages(client.Builds.Pages(cmd.Context(), kibotos.ListBuildsRequest{}))
	if err != nil {
		return nil, "", err
	}
	a.warnUnavailableZones("builds", page.UnavailableZones)
	builds := page.Data
	slices.Reverse(builds) // the newest are the likely ones
	if eligible != nil {
		builds = slices.DeleteFunc(builds, func(b kibotos.Build) bool { return !eligible(&b) })
	}
	if len(builds) == 0 {
		return nil, "", &CLIError{ExitCode: ExitError, Code: "no_matching_build", Message: "no matching builds found",
			Hint: "Start one with `kibo template build` or `kibo pack build`."}
	}
	id, _, err = pickResource(a, title, "Build", builds, func(b kibotos.Build) prompt.Option {
		return prompt.Option{Value: b.ID, Label: b.ID, Description: strings.Join([]string{string(b.Kind), buildName(&b), string(b.Status), output.FormatTime(b.CreatedAt)}, " · ")}
	})
	return client, id, err
}

func (a *App) renderBuild(b *kibotos.Build) error {
	items := []output.KV{
		{Key: "ID", Value: b.ID}, {Key: "Kind", Value: string(b.Kind)}, {Key: "Status", Value: a.printer().FormatStatus(string(b.Status))},
	}
	add := func(key, value string) {
		if value != "" {
			items = append(items, output.KV{Key: key, Value: value})
		}
	}
	add("Name", deref(b.DisplayName))
	add("Revision Of", deref(b.RevisionOf))
	add("Tags", strings.Join(b.Tags, ", "))
	add("Zone", b.Zone)
	add("Image", deref(b.Source.Image))
	add("Containerfile", deref(b.Source.Containerfile))
	add("Target", deref(b.Source.Target))
	if b.Result != nil {
		add("Result", b.Result.ID)
		add("Revision", b.Result.Revision)
	}
	if b.Failure != nil {
		add("Failure", fmt.Sprintf("%s (%s)", b.Failure.Message, b.Failure.Code))
	}
	add("Created", output.FormatTime(b.CreatedAt))
	if b.StartedAt != nil {
		add("Started", output.FormatTimePtr(b.StartedAt))
	}
	if b.EndedAt != nil {
		add("Ended", output.FormatTimePtr(b.EndedAt))
	}
	return a.renderCatalogResource(b.ID, b, items)
}

func (a *App) newBuildGetCmd() *cobra.Command {
	return &cobra.Command{Use: "get [build]", Short: "Show a build", Args: cobra.MaximumNArgs(1),
		Example: "  kibo build get bld_123 --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, id, err := a.resolveBuild(cmd, args, "Select a build:", nil)
			if err != nil {
				return err
			}
			build, err := client.Builds.Get(cmd.Context(), id)
			if err != nil {
				return err
			}
			return a.renderBuild(build)
		},
	}
}

func (a *App) newBuildCancelCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "cancel [build]", Short: "Cancel a build that has not ended", Args: cobra.MaximumNArgs(1),
		Example: "  kibo build cancel bld_123 --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, id, err := a.resolveBuild(cmd, args, "Select a build to cancel:", func(b *kibotos.Build) bool {
				return b.Status != kibotos.BuildStatusRegistering && !slices.Contains(buildEnds, b.Status)
			})
			if err != nil {
				return err
			}
			build, err := client.Builds.Cancel(cmd.Context(), id, templateWriteOptions(cmd)...)
			if err != nil {
				return err
			}
			return a.renderBuild(build)
		},
	}
	addTemplateWriteFlags(cmd)
	return cmd
}

func (a *App) newBuildLogsCmd() *cobra.Command {
	var follow bool
	cmd := &cobra.Command{Use: "logs [build]", Aliases: []string{"log"}, Short: "Print the log of a build", Args: cobra.MaximumNArgs(1),
		Long:    "Print the log of a build to stdout. After the build has ended, only the last 100 KiB are left.\nThe exit status says whether the log could be read, not whether the build succeeded.",
		Example: "  kibo build logs bld_123\n  kibo build logs -f bld_123",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, id, err := a.resolveBuild(cmd, args, "Select a build:", nil)
			if err != nil {
				return err
			}
			p := a.printer()
			var text strings.Builder
			var out io.Writer = p.Out
			if p.IsJSON() {
				out = &text
			}
			complete := follow
			if follow {
				err = client.Builds.FollowLogs(cmd.Context(), id, out)
				if errors.Is(err, context.Canceled) {
					return &errorWithHint{Err: err, Hint: fmt.Sprintf("Build %s continues in Kibotos. Cancel it with `kibo build cancel %s`.", id, id)}
				}
			} else {
				complete, err = a.printBuildLog(cmd.Context(), client, id, out)
			}
			if err != nil {
				return err
			}
			if p.IsJSON() {
				return p.JSON(struct {
					BuildID  string `json:"build_id"`
					Data     string `json:"data"`
					Complete bool   `json:"complete"`
				}{id, text.String(), complete})
			}
			if !complete {
				p.Hintf("The build is still running. Follow it with `kibo build logs -f %s`.", id)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Print new text until the build has ended")
	return cmd
}

// printBuildLog writes what the log has now. It reports whether that is all
// there will ever be.
func (a *App) printBuildLog(ctx context.Context, client *kibotos.Client, id string, out io.Writer) (bool, error) {
	for offset := 0; ; {
		part, err := client.Builds.Logs(ctx, id, kibotos.BuildLogsRequest{Offset: offset})
		if err != nil {
			return false, err
		}
		if offset == 0 && part.Offset > 0 {
			a.printer().Warnf("the first %s of the log are no longer kept", formatBytes(int64(part.Offset)))
		}
		if _, err := io.WriteString(out, part.Data); err != nil {
			return false, err
		}
		if part.Complete || part.NextOffset <= offset {
			return part.Complete, nil
		}
		offset = part.NextOffset
	}
}
