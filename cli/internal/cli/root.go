package cli

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fatih/color"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/felinics/kibotos-sdk/cli/internal/auth"
	"github.com/felinics/kibotos-sdk/cli/internal/config"
	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
)

const (
	defaultWaitTimeoutSeconds     = 300
	defaultPollIntervalForPolling = 1 * time.Second
)

// BuildInfo carries CLI version metadata injected at build time.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

// Options configures a CLI application instance (primarily for testing and embedding).
type Options struct {
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	Store       *config.Store
	EnvLookup   func(string) string
	HTTPClient  *http.Client
	OpenBrowser func(string) error
	// ListenTCP replaces the tunnel listener factory (tests).
	ListenTCP            func(context.Context, string, string) (net.Listener, error)
	PollIntervalOverride time.Duration
	InteractiveOverride  *bool
	ColorOverride        *bool
	Build                BuildInfo
}

// App holds shared runtime dependencies and global flags for a kibo CLI invocation.
type App struct {
	stdin                io.Reader
	stdout               io.Writer
	stderr               io.Writer
	warnedOrgEnv         bool
	store                *config.Store
	envLookup            func(string) string
	httpClient           *http.Client
	openBrowser          func(string) error
	listenTCP            func(context.Context, string, string) (net.Listener, error)
	pollIntervalOverride time.Duration
	interactiveOverride  *bool
	colorOverride        *bool
	build                BuildInfo
	prompterInst         *prompt.Prompter
	// rawArgs are the command-line arguments passed to Execute, for hints.
	rawArgs []string

	// Global persistent flags
	flagJSON    bool
	flagOutput  string
	flagQuiet   bool
	flagNoInput bool
	flagYes     bool
	flagNoColor bool
	flagProfile string
	flagOrg     string
	flagAPIKey  string
	flagAPIURL  string

	// authSource records where the credential of the last requireClient call came from.
	authSource string
	// activeWait is set while a command waits for a resource, for error hints.
	activeWait *waitTarget
}

// NewRootCommand builds the complete `kibo` cobra command tree.
func NewRootCommand(opts Options) *cobra.Command {
	return newRootCommand(newApp(opts))
}

func newRootCommand(app *App) *cobra.Command {
	var version bool

	root := &cobra.Command{
		Use:           "kibo",
		Short:         "Run commands and manage Kibotos workspaces, files, tunnels, volumes, Packs, and networking",
		Long:          "kibo is the official command-line interface for Kibotos.\nManage workspaces, run commands, transfer files, and open tunnels. Configure volumes, Packs, exposures, and networking.",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return unknownCommandError(cmd, args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if version {
				return app.renderVersion()
			}
			return cmd.Help()
		},
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return app.validateOutputFlags(cmd)
		},
	}

	root.SetIn(app.stdin)
	root.SetOut(app.stdout)
	root.SetErr(app.stderr)
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return wrapUsageError(err)
	})

	root.Flags().BoolVarP(&version, "version", "v", false, "Print kibo CLI version information")

	pf := root.PersistentFlags()
	pf.BoolVar(&app.flagJSON, "json", false, "Output valid JSON to stdout (shorthand for -o json)")
	pf.StringVarP(&app.flagOutput, "output", "o", "", "Output format: table or json (env: KIBO_OUTPUT)")
	pf.BoolVarP(&app.flagQuiet, "quiet", "q", false, "Output only the primary value (such as an ID or URL) and suppress progress messages")
	pf.BoolVar(&app.flagNoInput, "no-input", false, "Disable interactive prompts and fail fast on missing inputs (env: KIBO_NO_INPUT)")
	pf.BoolVarP(&app.flagYes, "yes", "y", false, "Skip destructive confirmation prompts (never starts or restarts workspaces)")
	pf.BoolVar(&app.flagNoColor, "no-color", false, "Disable colored output (env: NO_COLOR)")
	pf.StringVar(&app.flagProfile, "profile", "", "Profile name to use (env: KIBO_PROFILE)")
	pf.StringVar(&app.flagOrg, "org", "", "Organization ID for user sessions (env: KIBO_ORG); API keys are fixed to one organization")
	pf.StringVar(&app.flagAPIKey, "api-key", "", "Kibotos API key for this command (env: KIBOTOS_API_KEY); kibo login --api-key saves one to the profile")
	pf.StringVar(&app.flagAPIURL, "api-url", "", "Override Kibotos API base URL")

	root.AddCommand(
		app.newLoginCmd(),
		app.newLogoutCmd(),
		app.newWhoamiCmd(),
		app.newOrgCmd(),
		app.newProfileCmd(),
		app.newZoneCmd(),
		app.newTemplateCmd(),
		app.newRegistryCmd(),
		app.newWorkspaceCmd(),
		app.newDesktopCmd(),
		app.newVolumeCmd(),
		app.newExposureCmd(),
		app.newExecCmd(),
		app.newShellCmd(),
		app.newCopyCmd(),
		app.newOpenCmd(),
		app.newFilesCmd(),
		app.newTunnelCmd(app.listenTCP),
		app.newPackCmd(),
		app.newEgressCmd(),
		app.newResolverCmd(),
		app.newVersionCmd(),
	)

	root.SuggestionsMinimumDistance = 2
	// Groups are runnable only to reject unknown subcommands; keep their help at
	// "[command]" by hiding the synthetic runnable usage line for them.
	root.SetUsageTemplate(strings.Replace(root.UsageTemplate(),
		"{{if .Runnable}}", `{{if and .Runnable (not (index .Annotations "`+groupAnnotation+`"))}}`, 1))
	app.installGroupGuards(root)

	return root
}

const groupAnnotation = "kibo.group"

// installGroupGuards makes every command group that is not runnable itself
// reject unknown subcommands with a usage error instead of printing help.
func (a *App) installGroupGuards(cmd *cobra.Command) {
	for _, sub := range cmd.Commands() {
		if sub.Hidden || sub.Name() == "help" || sub.Name() == "completion" {
			continue
		}
		if !sub.Runnable() && sub.HasSubCommands() {
			sub.Args = cobra.ArbitraryArgs
			sub.RunE = a.runGroup
			sub.SuggestionsMinimumDistance = 2
			if sub.Annotations == nil {
				sub.Annotations = map[string]string{}
			}
			sub.Annotations[groupAnnotation] = "true"
		}
		a.installGroupGuards(sub)
	}
}

// runGroup handles a group invoked without a subcommand or with an unknown one.
func (a *App) runGroup(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return unknownCommandError(cmd, args[0])
	}
	if a.outputFormat() == output.FormatJSON {
		var names []string
		for _, sub := range cmd.Commands() {
			if sub.IsAvailableCommand() {
				names = append(names, sub.Name())
			}
		}
		return &CLIError{
			ExitCode: ExitUsage,
			Code:     "invalid_usage",
			Message:  fmt.Sprintf("`%s` requires a subcommand", cmd.CommandPath()),
			Hint:     fmt.Sprintf("Run `%s --help` to see available commands.", cmd.CommandPath()),
			Details:  map[string]any{"available_commands": names},
		}
	}
	return cmd.Help()
}

func unknownCommandError(cmd *cobra.Command, name string) *CLIError {
	path := cmd.CommandPath()
	e := &CLIError{
		ExitCode: ExitUsage,
		Code:     "invalid_usage",
		Message:  fmt.Sprintf("unknown command %q for %q", name, path),
		Hint:     fmt.Sprintf("Run `%s --help` to see available commands.", path),
	}
	if suggestions := closestSuggestions(name, cmd.SuggestionsFor(name)); len(suggestions) > 0 {
		full := make([]string, len(suggestions))
		for i, s := range suggestions {
			full[i] = path + " " + s
		}
		e.Hint = fmt.Sprintf("Did you mean `%s`?", strings.Join(full, "`, `"))
		e.Details = map[string]any{"suggestions": full}
	}
	return e
}

// closestSuggestions keeps the candidates at the smallest edit distance from
// typed, in their original order.
func closestSuggestions(typed string, candidates []string) []string {
	best := -1
	var out []string
	for _, c := range candidates {
		switch d := editDistance(typed, c); {
		case best < 0 || d < best:
			best, out = d, []string{c}
		case d == best:
			out = append(out, c)
		}
	}
	return out
}

// editDistance is the case-insensitive optimal string alignment distance:
// Levenshtein distance that also counts an adjacent transposition as one edit.
func editDistance(a, b string) int {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	d := make([][]int, len(ra)+1)
	for i := range d {
		d[i] = make([]int, len(rb)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(ra)][len(rb)]
}

// Execute runs the kibo CLI with args and returns the process exit code.
func Execute(ctx context.Context, args []string, opts Options) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	envLookup := opts.EnvLookup
	if envLookup == nil {
		envLookup = os.Getenv
	}

	app := newApp(opts)
	app.rawArgs = args
	root := newRootCommand(app)
	root.SetArgs(args)

	if cmd, err := root.ExecuteContextC(ctx); err != nil {
		if status, ok := err.(processStatus); ok {
			return int(status)
		}
		code, detail := classifyError(err, hintContext{Cmd: cmd, AuthSource: app.authSource, Wait: app.activeWait})
		if code == ExitUsage && detail.Hint == "" && cmd != nil {
			detail.Hint = fmt.Sprintf("Run `%s --help` for accepted arguments and flags.", cmd.CommandPath())
		}
		if argsWantJSON(args, envLookup) {
			p := &output.Printer{Out: opts.Stdout, Err: opts.Stderr, Format: output.FormatJSON}
			p.ErrorJSON(jsonErrorEnvelope{Error: detail})
		} else {
			colorErr := stderrColorForExecute(args, opts, envLookup)
			errLabel := styleText(colorErr, color.FgRed, color.Bold, "Error:")
			_, _ = fmt.Fprintf(opts.Stderr, "%s %s\n", errLabel, errorMessageLine(detail))
			if formattedDetails := errorDetailsLine(detail); formattedDetails != "" {
				detLabel := styleText(colorErr, color.Faint, color.FgWhite, "Details:")
				_, _ = fmt.Fprintf(opts.Stderr, "%s %s\n", detLabel, formattedDetails)
			}
			if detail.RequestID != "" {
				reqLabel := styleText(colorErr, color.Faint, color.FgWhite, "Request ID:")
				_, _ = fmt.Fprintf(opts.Stderr, "%s %s\n", reqLabel, detail.RequestID)
			}
			if detail.Usage != "" {
				_, _ = fmt.Fprintf(opts.Stderr, "Usage: %s\n", detail.Usage)
			}
			if detail.Hint != "" {
				hintLabel := styleText(colorErr, color.FgCyan, color.Bold, "Hint:")
				_, _ = fmt.Fprintf(opts.Stderr, "%s %s\n", hintLabel, detail.Hint)
			}
		}
		return code
	}
	return ExitOK
}

func errorMessageLine(d jsonErrorDetail) string {
	if d.humanMessage != "" {
		return d.humanMessage
	}
	return d.Message
}

func errorDetailsLine(d jsonErrorDetail) string {
	if d.humanDetails != "" {
		return d.humanDetails
	}
	return formatErrorDetails(d.Details)
}

func styleText(enabled bool, attr1, attr2 color.Attribute, text string) string {
	c := color.New(attr1, attr2)
	if enabled {
		c.EnableColor()
	} else {
		c.DisableColor()
	}
	return c.Sprint(text)
}

func stderrColorForExecute(args []string, opts Options, envLookup func(string) string) bool {
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--no-color" || arg == "--no-color=true" {
			return false
		}
	}
	if envLookup("NO_COLOR") != "" || strings.EqualFold(envLookup("TERM"), "dumb") {
		return false
	}
	if opts.ColorOverride != nil {
		return *opts.ColorOverride
	}
	return isTerminalWriter(opts.Stderr)
}

func newApp(opts Options) *App {
	envLookup := opts.EnvLookup
	if envLookup == nil {
		envLookup = os.Getenv
	}
	store := opts.Store
	if store == nil {
		store = config.NewStore(envLookup)
	}
	stdin := opts.Stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	listenTCP := opts.ListenTCP
	if listenTCP == nil {
		listenTCP = (&net.ListenConfig{}).Listen
	}
	openBrowser := opts.OpenBrowser
	if openBrowser == nil {
		openBrowser = auth.OpenBrowser
	}
	build := opts.Build
	if build.Version == "" {
		build.Version = "0.2.0"
	}
	return &App{
		stdin:                stdin,
		stdout:               stdout,
		stderr:               stderr,
		store:                store,
		envLookup:            envLookup,
		httpClient:           opts.HTTPClient,
		openBrowser:          openBrowser,
		listenTCP:            listenTCP,
		pollIntervalOverride: opts.PollIntervalOverride,
		interactiveOverride:  opts.InteractiveOverride,
		colorOverride:        opts.ColorOverride,
		build:                build,
	}
}

func (a *App) effectiveOutputRaw() string {
	if strings.TrimSpace(a.flagOutput) != "" {
		return strings.TrimSpace(a.flagOutput)
	}
	if v := strings.TrimSpace(a.envLookup("KIBO_OUTPUT")); v != "" {
		return v
	}
	if v := strings.TrimSpace(a.envLookup("KIBOTOS_OUTPUT")); v != "" {
		return v
	}
	return "table"
}

func (a *App) validateOutputFlags(cmd *cobra.Command) error {
	if a.flagJSON {
		return nil
	}
	raw := a.effectiveOutputRaw()
	switch strings.ToLower(raw) {
	case "", "table", "json":
		return nil
	default:
		return usageError("invalid output format %q: must be table or json", raw)
	}
}

func (a *App) outputFormat() output.Format {
	if a.flagJSON || strings.EqualFold(a.effectiveOutputRaw(), "json") {
		return output.FormatJSON
	}
	return output.FormatTable
}

func (a *App) isInteractive() bool {
	if a.flagNoInput || a.flagQuiet || a.outputFormat() == output.FormatJSON {
		return false
	}
	if isEnvTruthy(a.envLookup("KIBO_NO_INPUT")) ||
		isEnvTruthy(a.envLookup("KIBOTOS_NO_INPUT")) ||
		isEnvTruthy(a.envLookup("CI")) {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(a.envLookup("TERM")), "dumb") {
		return false
	}
	if a.interactiveOverride != nil {
		return *a.interactiveOverride
	}
	return isTerminalReader(a.stdin) && isTerminalWriter(a.stderr)
}

// stdinIsTerminal reports whether stdin is a terminal, honoring InteractiveOverride.
func (a *App) stdinIsTerminal() bool {
	if a.interactiveOverride != nil {
		return *a.interactiveOverride
	}
	return isTerminalReader(a.stdin)
}

func (a *App) colorEnabledFor(w io.Writer) bool {
	if a.flagNoColor || a.flagQuiet || a.outputFormat() == output.FormatJSON {
		return false
	}
	if a.envLookup("NO_COLOR") != "" || strings.EqualFold(strings.TrimSpace(a.envLookup("TERM")), "dumb") {
		return false
	}
	if a.colorOverride != nil {
		return *a.colorOverride
	}
	return isTerminalWriter(w)
}

func (a *App) prompter() *prompt.Prompter {
	if a.prompterInst == nil {
		a.prompterInst = prompt.New(a.stdin, a.stderr, a.colorEnabledFor(a.stderr))
	}
	return a.prompterInst
}

func (a *App) remainingStdin() io.Reader {
	if a.prompterInst != nil {
		return a.prompterInst.RemainingInput()
	}
	return a.stdin
}

func (a *App) printer() *output.Printer {
	ttyErr := isTerminalWriter(a.stderr)
	if a.interactiveOverride != nil {
		ttyErr = *a.interactiveOverride
	}
	return &output.Printer{
		Out:      a.stdout,
		Err:      a.stderr,
		Format:   a.outputFormat(),
		Quiet:    a.flagQuiet,
		ColorOut: a.colorEnabledFor(a.stdout),
		ColorErr: a.colorEnabledFor(a.stderr),
		TTYErr:   ttyErr,
	}
}

func (a *App) userAgent() string {
	return "kibo-cli/" + a.build.Version
}

func (a *App) loadAndResolve(consoleURLOverride string) (*config.Config, config.Resolved, error) {
	cfg, err := a.store.Load()
	if err != nil {
		return nil, config.Resolved{}, err
	}
	res := a.store.Resolve(cfg, config.Overrides{
		Profile:    a.flagProfile,
		APIKey:     a.flagAPIKey,
		APIURL:     a.flagAPIURL,
		ConsoleURL: consoleURLOverride,
		Org:        a.flagOrg,
	})
	return cfg, res, nil
}

type orgHeaderTransport struct {
	base  http.RoundTripper
	orgID string
}

func (t *orgHeaderTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if t.orgID != "" && clone.Header.Get("X-Kibotos-Organization") == "" {
		clone.Header.Set("X-Kibotos-Organization", t.orgID)
	}
	return t.base.RoundTrip(clone)
}

func (a *App) newClientFromResolved(res config.Resolved) (*kibotos.Client, error) {
	cred := res.Credential()
	if cred == "" {
		return nil, unauthenticatedError(
			"not authenticated: no Kibotos session or API key configured",
			"Run `kibo login` to sign in interactively, or set KIBOTOS_API_KEY.",
		)
	}
	opts := []kibotos.ClientOption{
		kibotos.WithBaseURL(res.APIURL),
		kibotos.WithUserAgent(a.userAgent()),
	}
	hc := a.httpClient
	if res.AuthType == "user_session" && strings.TrimSpace(res.OrganizationID) != "" {
		baseClient := hc
		if baseClient == nil {
			baseClient = &http.Client{}
		}
		baseRT := baseClient.Transport
		if baseRT == nil {
			baseRT = http.DefaultTransport
		}
		wrapped := *baseClient
		wrapped.Transport = &orgHeaderTransport{base: baseRT, orgID: strings.TrimSpace(res.OrganizationID)}
		hc = &wrapped
	}
	if hc != nil {
		opts = append(opts, kibotos.WithHTTPClient(hc))
	}
	client, err := kibotos.NewClient(cred, opts...)
	if err != nil {
		return nil, usageError("%v", err)
	}
	return client, nil
}

// checkOrgOverride rejects an explicit --org together with an API key, and warns
// once when KIBO_ORG is ignored for an API key. It decides from the resolved
// configuration, so it never needs a request.
//
// When the environment organization is ignored, res falls back to the
// organization the saved profile records for the key, or to none.
func (a *App) checkOrgOverride(cfg *config.Config, res *config.Resolved) error {
	if res.AuthType != "api_key" {
		return nil
	}
	if strings.TrimSpace(a.flagOrg) != "" {
		return usageErrorWithHint(
			"Remove --org, or run `kibo login` to use a user session.",
			"%s", "--org applies only to signed-in user sessions; API keys are fixed to one organization",
		)
	}
	if res.OrgSource == "env" && !a.warnedOrgEnv {
		a.warnedOrgEnv = true
		a.printer().Warnf("%s is ignored for API keys; an API key is fixed to one organization.", orDefaultRef(res.OrgSourceVar, "KIBO_ORG"))
	}
	if res.OrgSource == "env" {
		if known := knownAPIKeyOrg(cfg, *res); known != "" {
			res.OrganizationID = known
			res.OrganizationName = cfg.Profiles[res.ProfileName].OrganizationName
			res.OrgSource = "profile"
		} else {
			res.OrganizationID, res.OrganizationName, res.OrgSource = "", "", ""
		}
	}
	return nil
}

// checkOrgFlag runs the --org check of requireClient before a guided command
// starts asking questions. It needs no request. Other configuration problems are
// left for requireClient to report.
func (a *App) checkOrgFlag() error {
	cfg, res, err := a.loadAndResolve("")
	if err != nil {
		return nil
	}
	return a.checkOrgOverride(cfg, &res)
}

func (a *App) requireClient() (*kibotos.Client, config.Resolved, error) {
	return a.requireClientOrg(false)
}

// requireClientForConsoleLink is requireClient for commands that build a Console
// URL (desktop). An API key whose organization is unknown (env or flag key) may
// name it with --org / KIBO_ORG for the link only. When the saved profile already
// knows the organization, a matching --org is accepted, a different one is
// rejected, and the link always uses the known organization.
func (a *App) requireClientForConsoleLink() (*kibotos.Client, config.Resolved, error) {
	return a.requireClientOrg(true)
}

// knownAPIKeyOrg returns the organization a saved profile records for the API key
// in use, or "" when it is unknown.
func knownAPIKeyOrg(cfg *config.Config, res config.Resolved) string {
	if cfg == nil || res.AuthType != "api_key" {
		return ""
	}
	if prof := cfg.Profiles[res.ProfileName]; prof != nil && strings.TrimSpace(prof.APIKey) != "" &&
		strings.TrimSpace(prof.APIKey) == res.APIKey {
		return strings.TrimSpace(prof.OrganizationID)
	}
	return ""
}

func (a *App) requireClientOrg(link bool) (*kibotos.Client, config.Resolved, error) {
	cfg, res, err := a.loadAndResolve("")
	if err != nil {
		return nil, config.Resolved{}, err
	}
	switch {
	case !link:
		if err := a.checkOrgOverride(cfg, &res); err != nil {
			return nil, res, err
		}
	case res.AuthType == "api_key":
		if known := knownAPIKeyOrg(cfg, res); known != "" {
			flag := strings.TrimSpace(a.flagOrg)
			if flag != known {
				// A different --org is rejected; with no flag only KIBO_ORG warns.
				if err := a.checkOrgOverride(cfg, &res); err != nil {
					return nil, res, err
				}
			}
			res.OrganizationID = known
			res.OrganizationName = cfg.Profiles[res.ProfileName].OrganizationName
		}
		// Unknown organization: --org / KIBO_ORG name the Console link only.
	}
	a.authSource = res.AuthSource
	client, err := a.newClientFromResolved(res)
	if err != nil {
		return nil, res, err
	}
	return client, res, nil
}

func (a *App) pollDelay() time.Duration {
	if a.pollIntervalOverride > 0 {
		return a.pollIntervalOverride
	}
	return defaultPollIntervalForPolling
}

func argsWantJSON(args []string, envLookup func(string) string) bool {
	explicitOutput := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if arg == "--json" || arg == "--json=true" {
			return true
		}
		if strings.HasPrefix(arg, "-o=") {
			explicitOutput = strings.TrimPrefix(arg, "-o=")
		} else if strings.HasPrefix(arg, "--output=") {
			explicitOutput = strings.TrimPrefix(arg, "--output=")
		} else if (arg == "-o" || arg == "--output") && i+1 < len(args) {
			explicitOutput = args[i+1]
			i++
		}
	}
	if explicitOutput != "" {
		return strings.EqualFold(strings.TrimSpace(explicitOutput), "json")
	}
	if envLookup != nil {
		if v := strings.TrimSpace(envLookup("KIBO_OUTPUT")); v != "" {
			return strings.EqualFold(v, "json")
		}
		if v := strings.TrimSpace(envLookup("KIBOTOS_OUTPUT")); v != "" {
			return strings.EqualFold(v, "json")
		}
	}
	return false
}

func isEnvTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func isTerminalReader(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	fd := f.Fd()
	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}

func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fd := f.Fd()
	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}

func parseLabels(entries []string) (map[string]string, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(entries))
	for _, entry := range entries {
		idx := strings.IndexByte(entry, '=')
		if idx <= 0 {
			return nil, usageError("invalid --label %q: expected key=value", entry)
		}
		k := strings.TrimSpace(entry[:idx])
		v := entry[idx+1:]
		if err := validateLabelKey(k); err != nil {
			return nil, err
		}
		if err := validateLabelValue(k, v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	if len(out) > maxUserLabels {
		return nil, usageError("too many labels (%d): at most %d labels are allowed", len(out), maxUserLabels)
	}
	return out, nil
}

func parseUpdateLabels(setEntries, unsetKeys []string) (map[string]*string, error) {
	if len(setEntries) == 0 && len(unsetKeys) == 0 {
		return nil, nil
	}
	out := make(map[string]*string, len(setEntries)+len(unsetKeys))
	for _, entry := range setEntries {
		idx := strings.IndexByte(entry, '=')
		if idx <= 0 {
			return nil, usageError("invalid --label %q: expected key=value", entry)
		}
		k := strings.TrimSpace(entry[:idx])
		v := entry[idx+1:]
		if err := validateLabelKey(k); err != nil {
			return nil, err
		}
		if err := validateLabelValue(k, v); err != nil {
			return nil, err
		}
		valCopy := v
		out[k] = &valCopy
	}
	for _, key := range unsetKeys {
		k := strings.TrimSpace(key)
		if err := validateLabelKey(k); err != nil {
			return nil, err
		}
		if _, exists := out[k]; exists {
			return nil, usageError("label %q cannot be both set and unset in the same update", k)
		}
		out[k] = nil
	}
	if len(out) > maxUserLabels {
		return nil, usageError("too many label changes (%d): at most %d labels are allowed", len(out), maxUserLabels)
	}
	return out, nil
}

func parseTimeoutAction(raw string) (kibotos.TimeoutAction, error) {
	switch strings.TrimSpace(raw) {
	case "":
		return "", nil
	case string(kibotos.TimeoutActionStop):
		return kibotos.TimeoutActionStop, nil
	case string(kibotos.TimeoutActionDelete):
		return kibotos.TimeoutActionDelete, nil
	default:
		return "", usageError("invalid timeout action %q: must be stop or delete", raw)
	}
}

func parseNetworkMode(raw string) (kibotos.NetworkMode, error) {
	switch strings.TrimSpace(raw) {
	case string(kibotos.NetworkModePublicInternet):
		return kibotos.NetworkModePublicInternet, nil
	case string(kibotos.NetworkModeDenyAll):
		return kibotos.NetworkModeDenyAll, nil
	default:
		return "", usageError("invalid network mode %q: must be public_internet or deny_all", raw)
	}
}

func parseTemplateOwner(raw string) (kibotos.TemplateOwner, error) {
	switch strings.TrimSpace(raw) {
	case "":
		return "", nil
	case string(kibotos.TemplateOwnerPlatform):
		return kibotos.TemplateOwnerPlatform, nil
	case string(kibotos.TemplateOwnerOrganization):
		return kibotos.TemplateOwnerOrganization, nil
	default:
		return "", usageError("invalid template owner %q: must be platform or organization", raw)
	}
}

func parseOptionalBool(raw, flagName string) (*bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, usageError("invalid --%s value %q: must be true or false", flagName, raw)
	}
	return &v, nil
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
