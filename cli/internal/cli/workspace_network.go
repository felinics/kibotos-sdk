package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

func (a *App) newWorkspaceNetworkCmd() *cobra.Command {
	var (
		mode                             string
		allow, deny, egresses, resolvers []string
		drain                            int
		wait                             bool
		noWait                           bool
		waitTimeout                      string
	)

	cmd := &cobra.Command{
		Use:   "network [id-or-name]",
		Short: "Update a workspace's outbound network policy",
		Long: `Update a workspace's outbound network policy.

  Rule flags alone (--allow, --deny, --egress, --resolver) merge into the current
  policy and keep every existing rule. They need public_internet; a deny_all
  workspace is never opened implicitly.
  --mode alone changes only the mode and keeps the current rules, except that
  deny_all removes them (a terminal asks first unless --yes is set).
  --mode together with rule flags replaces the whole policy.`,
		Example: "  kibo ws network\n" +
			"  kibo ws network wks_123 --allow 203.0.113.0/24\n" +
			"  kibo ws network wks_123 --mode public_internet --no-input\n" +
			"  kibo ws network wks_123 --mode public_internet --deny 198.51.100.2 --no-input --json",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref := firstArg(args)
			if isNetworkAddressArg(ref) {
				return addressNotWorkspaceError(ref)
			}
			var (
				parsedMode kibotos.NetworkMode
				err        error
			)
			hasRules := len(allow)+len(deny)+len(egresses)+len(resolvers) != 0
			modeSet := cmd.Flags().Changed("mode")
			if modeSet {
				parsedMode, err = parseNetworkMode(mode)
				if err != nil {
					return err
				}
				if parsedMode == kibotos.NetworkModeDenyAll && hasRules {
					return usageError("deny_all requires empty allow, deny, egress and resolver lists")
				}
			} else if !hasRules && !a.isInteractive() {
				return missingFlagError("--mode", "Pass --mode public_internet or --mode deny_all.")
			}

			params, err := parseWorkspaceNetwork(allow, deny, egresses, resolvers)
			if err != nil {
				return err
			}
			params.DrainSeconds, err = optionalIntFlag(cmd, "drain-seconds", drain, 0, 3600)
			if err != nil {
				return err
			}
			wait, _ := cmd.Flags().GetBool("wait")
			noWait, _ := cmd.Flags().GetBool("no-wait")
			waitTimeout, _ := cmd.Flags().GetString("wait-timeout")
			shouldWait, waitDur, err := resolveWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}

			ctx := cmd.Context()
			client, wsID, ws, err := a.resolveCommandWorkspace(ctx, ref, nil, "", "Select a workspace to update network policy:")
			if err != nil {
				return err
			}
			current := func() (*kibotos.Workspace, error) {
				if ws == nil {
					ws, err = client.Workspaces.Get(ctx, wsID)
				}
				return ws, err
			}

			var note string
			switch {
			case modeSet:
				params.Mode = parsedMode
				switch {
				case hasRules:
					// Explicit mode with explicit rules is a full replacement, so
					// no current resolver can be left behind.
				case parsedMode == kibotos.NetworkModeDenyAll:
					// deny_all always clears the rules; only a terminal asks first.
					// One read tells whether there is anything to change.
					cur, err := current()
					if err != nil {
						return err
					}
					if cur.Network.Mode == parsedMode {
						return a.networkNoop(cur, parsedMode)
					}
					params.ExpectedRevision = cur.Network.Revision
					if a.isInteractive() {
						if err := a.confirmDropNetworkRules(cur); err != nil {
							return err
						}
					}
				default:
					// Only the mode changes; keep the current rules.
					cur, err := current()
					if err != nil {
						return err
					}
					if cur.Network.Mode == parsedMode {
						return a.networkNoop(cur, parsedMode)
					}
					params.ExpectedRevision = cur.Network.Revision
					params.Allow, params.Deny = cur.Network.Allow, cur.Network.Deny
					params.Egresses, params.Resolvers = cur.Network.Egresses, cur.Network.Resolvers
				}
			case hasRules:
				// Rules without a mode merge into a public_internet policy. A
				// deny_all workspace is never opened implicitly.
				cur, err := current()
				if err != nil {
					return err
				}
				if cur.Network.Mode == kibotos.NetworkModeDenyAll {
					return &CLIError{
						ExitCode: ExitError,
						Code:     "invalid_state",
						Message:  fmt.Sprintf("%s uses deny_all; rule flags need public_internet", resourceLabel(cur.ID, cur.Name)),
						Hint: fmt.Sprintf("Switch explicitly with `kibo ws network %s --mode public_internet%s`.",
							orDefaultRef(ref, cur.ID), networkRuleFlagsText(allow, deny, egresses, resolvers)),
					}
				}
				flagged := params
				params.ExpectedRevision = cur.Network.Revision
				params.Mode = kibotos.NetworkModePublicInternet
				params.Allow = editNetworkAddresses(cur.Network.Allow, flagged.Allow, false)
				params.Deny = editNetworkAddresses(cur.Network.Deny, flagged.Deny, false)
				params.Egresses, params.Resolvers = cur.Network.Egresses, cur.Network.Resolvers
				if len(flagged.Egresses) > 0 {
					params.Egresses = flagged.Egresses
					if len(flagged.Resolvers) == 0 && len(cur.Network.Egresses) > 0 {
						params.Resolvers, note = followEgress(params.Resolvers, cur.Network.Egresses[0].EgressID, flagged.Egresses[0].EgressID)
					}
				}
				if len(flagged.Resolvers) > 0 {
					params.Resolvers = flagged.Resolvers
				}
			default:
				cur, err := current()
				if err != nil {
					return err
				}
				chosen, err := a.promptNetworkMode(cur)
				if err != nil {
					return err
				}
				if chosen == cur.Network.Mode {
					return a.networkNoop(cur, chosen)
				}
				params.Mode = chosen
				params.ExpectedRevision = cur.Network.Revision
				if chosen == kibotos.NetworkModeDenyAll {
					if err := a.confirmDropNetworkRules(cur); err != nil {
						return err
					}
				} else {
					params.Allow, params.Deny = cur.Network.Allow, cur.Network.Deny
					params.Egresses, params.Resolvers = cur.Network.Egresses, cur.Network.Resolvers
				}
			}
			if err := a.setWorkspaceNetwork(ctx, client, wsID, ws, params, shouldWait, waitDur); err != nil {
				return err
			}
			if note != "" {
				_, _ = fmt.Fprintln(a.stderr, note)
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&mode, "mode", "", "Outbound network mode: public_internet or deny_all")
	f.StringArrayVar(&allow, "allow", nil, "Allowed outbound IP or CIDR (repeatable)")
	f.StringArrayVar(&deny, "deny", nil, "Denied outbound IP or CIDR (repeatable)")
	f.StringArrayVar(&egresses, "egress", nil, "Egress rule as egress_id=IP_OR_CIDR[,IP_OR_CIDR...]")
	f.StringArrayVar(&resolvers, "resolver", nil, "Resolver as resolver_id (direct) or resolver_id=egress_id")
	f.IntVar(&drain, "drain-seconds", 0, "Seconds to drain connections on the previous egress path (0–3600)")
	addWaitFlags(cmd, &wait, &noWait, &waitTimeout, "the network policy is applied")
	for _, child := range []*cobra.Command{
		a.newWorkspaceNetworkAddressesCmd(true), a.newWorkspaceNetworkAddressesCmd(false),
		a.newWorkspaceNetworkEgressCmd(), a.newWorkspaceNetworkResolverCmd(),
	} {
		preserveNetworkWorkspaceName(cmd, child)
		cmd.AddCommand(child)
	}
	return cmd
}

// A workspace can have the same name as an incremental subcommand. A full
// policy flag disambiguates the legacy form, such as network allow --mode deny_all.
func preserveNetworkWorkspaceName(parent, child *cobra.Command) {
	names := []string{"mode", "allow", "deny", "egress", "resolver", "drain-seconds"}
	for _, name := range names {
		flag := *parent.Flags().Lookup(name)
		flag.Hidden = true
		child.Flags().AddFlag(&flag)
	}
	run := child.RunE
	child.RunE = func(cmd *cobra.Command, args []string) error {
		for _, name := range names {
			if !cmd.Flags().Changed(name) {
				continue
			}
			if len(args) != 0 || cmd.Flags().Changed("remove") || cmd.Flags().Changed("clear") || cmd.Flags().Changed("via-egress") {
				return usageError("full network policy flags cannot be combined with incremental network arguments or flags")
			}
			return parent.RunE(cmd, []string{child.Name()})
		}
		return run(cmd, args)
	}
}

type workspaceNetworkEdit struct {
	ref    string
	adding bool
	apply  func(context.Context, *kibotos.Client, *kibotos.Workspace, *kibotos.WorkspaceNetworkInput) error
	after  func() // runs on stderr once the policy is saved
}

func (a *App) configureNetworkEdit(cmd *cobra.Command, parse func([]string) (workspaceNetworkEdit, error)) {
	var wait, noWait bool
	var waitTimeout string
	addWaitFlags(cmd, &wait, &noWait, &waitTimeout, "the network policy is applied")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		edit, err := parse(args)
		if err != nil {
			return err
		}
		shouldWait, timeout, err := resolveWait(cmd, wait, noWait, waitTimeout)
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("wait-timeout") && !shouldWait {
			if _, err := transitionTimeout(waitTimeout); err != nil {
				return err
			}
		}
		ctx := cmd.Context()
		var filter func(kibotos.Workspace) bool
		const noPublic = "no workspaces in public_internet mode found"
		if edit.adding {
			filter = func(w kibotos.Workspace) bool { return w.Network.Mode != kibotos.NetworkModeDenyAll }
		}
		client, id, _, err := a.resolveCommandWorkspace(ctx, edit.ref, filter, noPublic, "Select a workspace to update network policy:")
		if err != nil {
			var cliErr *CLIError
			if edit.adding && errors.As(err, &cliErr) && cliErr.Code == "no_matching_workspace" && cliErr.Message == noPublic {
				cliErr.Hint = "Switch one with `kibo ws network <workspace> --mode public_internet`."
			}
			return err
		}
		ws, err := client.Workspaces.Get(ctx, id)
		if err != nil {
			return err
		}
		policy := ws.Network
		if edit.adding && policy.Mode == kibotos.NetworkModeDenyAll {
			return &CLIError{
				ExitCode: ExitError,
				Code:     "invalid_state",
				Message:  "cannot add network rules in deny_all mode",
				Hint:     fmt.Sprintf("Switch to public_internet first with `kibo ws network %s --mode public_internet`.", id),
			}
		}
		params := kibotos.WorkspaceNetworkInput{
			Mode: policy.Mode, Allow: policy.Allow, Deny: policy.Deny,
			Egresses: policy.Egresses, Resolvers: policy.Resolvers,
			ExpectedRevision: policy.Revision,
		}
		if err := edit.apply(ctx, client, ws, &params); err != nil {
			return err
		}
		if err := a.setWorkspaceNetwork(ctx, client, id, ws, params, shouldWait, timeout); err != nil {
			return err
		}
		if edit.after != nil {
			edit.after()
		}
		return nil
	}
}

func addressNotWorkspaceError(arg string) error {
	return usageErrorWithHint(
		"Pass a workspace ID or name. To edit an address list, use `kibo ws network allow|deny [workspace] <ip-or-cidr...>`.",
		"%s is an address, not a workspace", arg)
}

// isNetworkAddressArg reports whether arg is an IP address or a CIDR, so it
// is never read as a workspace reference.
func isNetworkAddressArg(arg string) bool {
	if net.ParseIP(arg) != nil {
		return true
	}
	_, _, err := net.ParseCIDR(arg)
	return err == nil
}

// promptNetworkMode asks for the outbound mode, defaulting to the current one.
func (a *App) promptNetworkMode(ws *kibotos.Workspace) (kibotos.NetworkMode, error) {
	options := []prompt.Option{
		{Value: string(kibotos.NetworkModePublicInternet), Label: "public_internet", Description: "Allow outbound internet access"},
		{Value: string(kibotos.NetworkModeDenyAll), Label: "deny_all", Description: "Block all outbound internet traffic"},
	}
	def := 0
	for i := range options {
		if options[i].Value == string(ws.Network.Mode) {
			def = i
			options[i].Description += " · current"
		}
	}
	title := fmt.Sprintf("Outbound network mode for %s:", resourceLabel(ws.ID, ws.Name))
	choice, err := a.prompter().Select(title, "Mode", options, def)
	if err != nil {
		return "", err
	}
	return kibotos.NetworkMode(choice.Value), nil
}

// droppedNetworkRules describes the rules deny_all would discard, or "" when
// there are none.
func droppedNetworkRules(n kibotos.WorkspaceNetwork) string {
	var parts []string
	count := func(n int, noun, plural string) {
		switch {
		case n == 1:
			parts = append(parts, "1 "+noun)
		case n > 1:
			parts = append(parts, fmt.Sprintf("%d %s", n, plural))
		}
	}
	count(len(n.Allow), "allow entry", "allow entries")
	count(len(n.Deny), "deny entry", "deny entries")
	if len(n.Egresses) > 0 {
		parts = append(parts, "the egress rule")
	}
	if len(n.Resolvers) > 0 {
		parts = append(parts, "the resolver rule")
	}
	switch len(parts) {
	case 0, 1:
		return strings.Join(parts, "")
	case 2:
		return parts[0] + " and " + parts[1]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + ", and " + parts[len(parts)-1]
}

// networkNoop reports that the requested mode is already set and still prints
// the workspace, like the other no-op commands, so JSON callers get a result.
func (a *App) networkNoop(ws *kibotos.Workspace, mode kibotos.NetworkMode) error {
	_, _ = fmt.Fprintf(a.stderr, "Network mode is already %s; nothing to change.\n", mode)
	return a.renderWorkspace(ws)
}

func orDefaultRef(ref, fallback string) string {
	if strings.TrimSpace(ref) == "" {
		return fallback
	}
	return ref
}

// networkRuleFlagsText rebuilds the rule flags the user passed, with a leading space.
func networkRuleFlagsText(allow, deny, egresses, resolvers []string) string {
	var b strings.Builder
	for _, group := range []struct {
		flag   string
		values []string
	}{{"--allow", allow}, {"--deny", deny}, {"--egress", egresses}, {"--resolver", resolvers}} {
		for _, v := range group.values {
			b.WriteString(" " + group.flag + " " + v)
		}
	}
	return b.String()
}

func (a *App) confirmDropNetworkRules(ws *kibotos.Workspace) error {
	dropped := droppedNetworkRules(ws.Network)
	if dropped == "" {
		return nil
	}
	ok, err := a.confirmDestructive(fmt.Sprintf("Switch %s to deny_all and remove %s?", resourceLabel(ws.ID, ws.Name), dropped))
	if err != nil {
		return err
	}
	if !ok {
		return prompt.ErrCancelled
	}
	return nil
}

// promptNetworkAddresses asks for addresses to add to the allow or deny list.
func (a *App) promptNetworkAddresses(list string) ([]string, error) {
	raw, err := a.prompter().Input(fmt.Sprintf("IP addresses or CIDRs to %s (space- or comma-separated)", list), "", func(raw string) error {
		values := splitNetworkAddresses(raw)
		if len(values) == 0 {
			return fmt.Errorf("enter at least one IP address or CIDR")
		}
		return validateNetworkAddresses(values, list)
	})
	if err != nil {
		return nil, err
	}
	return splitNetworkAddresses(raw), nil
}

func splitNetworkAddresses(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
}

// pickNetworkAddress chooses one existing entry to remove.
func (a *App) pickNetworkAddress(list string, current []string) (string, error) {
	options := make([]prompt.Option, len(current))
	for i, address := range current {
		options[i] = prompt.Option{Value: address, Label: address}
	}
	choice, err := a.prompter().Select(fmt.Sprintf("Select an address to remove from the %s list:", list), "Address", options, 0)
	if err != nil {
		return "", err
	}
	return choice.Value, nil
}

// setWorkspaceNetwork saves the policy. read is the workspace the policy was
// computed from, if any; it names the workspace in the conflict hint.
func (a *App) setWorkspaceNetwork(ctx context.Context, client *kibotos.Client, id string, read *kibotos.Workspace, params kibotos.WorkspaceNetworkInput, shouldWait bool, timeout time.Duration) error {
	ws, err := client.Workspaces.SetNetwork(ctx, id, params)
	if err != nil {
		var apiErr *kibotos.APIError
		if params.ExpectedRevision != nil && errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict && apiErr.Code == "conflict" {
			label := id
			if read != nil {
				label = resourceLabel(read.ID, read.Name)
			}
			return &errorWithHint{Err: err, Hint: fmt.Sprintf("The network policy of %s changed after kibo read it. Run the command again to apply your change on top of the new policy.", label)}
		}
		return err
	}
	if shouldWait && ws.Status != kibotos.WorkspaceStatusStopped && !networkApplied(ws) {
		stopSpin := a.printer().StartSpinner(fmt.Sprintf("Waiting for network policy %q to apply on workspace %s...", params.Mode, id))
		ws, err = a.waitWorkspaceNetworkApplied(ctx, client, id, ws.Network, timeout)
		if err != nil {
			stopSpin(fmt.Sprintf("Failed applying network policy on %s", id), false)
			return err
		}
		stopSpin(fmt.Sprintf("Network policy %q applied on %s", params.Mode, id), true)
	}
	return a.renderWorkspace(ws)
}

func (a *App) newWorkspaceNetworkAddressesCmd(allow bool) *cobra.Command {
	name := "deny"
	if allow {
		name = "allow"
	}
	var remove bool
	cmd := &cobra.Command{
		Use:     name + " [workspace] <ip-or-cidr...>",
		Short:   "Add or remove addresses in the outbound " + name + " list",
		Example: fmt.Sprintf("  kibo ws network %[1]s 203.0.113.0/24\n  kibo ws network %[1]s wks_123 203.0.113.0/24 --no-input --json", name),
		Args:    cobra.ArbitraryArgs,
	}
	cmd.Flags().BoolVar(&remove, "remove", false, "Remove the given addresses")
	a.configureNetworkEdit(cmd, func(args []string) (workspaceNetworkEdit, error) {
		var edit workspaceNetworkEdit
		if len(args) > 0 && !isNetworkAddressArg(args[0]) {
			edit.ref, args = args[0], args[1:]
		}
		if strings.TrimSpace(edit.ref) == "" && !a.isInteractive() {
			return edit, missingWorkspaceRef()
		}
		if len(args) == 0 && !a.isInteractive() {
			return edit, usageErrorWithHint("Pass one or more IP addresses or CIDRs, for example 192.0.2.10 or 10.0.0.0/8.", "network %s requires at least one IP address or CIDR", name)
		}
		if err := validateNetworkAddresses(args, name); err != nil {
			return edit, err
		}
		edit.adding = !remove
		edit.apply = func(_ context.Context, _ *kibotos.Client, ws *kibotos.Workspace, params *kibotos.WorkspaceNetworkInput) error {
			target := &params.Deny
			if allow {
				target = &params.Allow
			}
			addresses := args
			if len(addresses) == 0 {
				var err error
				if remove {
					if len(*target) == 0 {
						return &CLIError{ExitCode: ExitError, Code: "no_matching_address",
							Message: fmt.Sprintf("workspace %s has no %s entries", resourceLabel(ws.ID, ws.Name), name)}
					}
					var address string
					address, err = a.pickNetworkAddress(name, *target)
					addresses = []string{address}
				} else {
					addresses, err = a.promptNetworkAddresses(name)
				}
				if err != nil {
					return err
				}
			}
			*target = editNetworkAddresses(*target, addresses, remove)
			return nil
		}
		return edit, nil
	})
	return cmd
}

func editNetworkAddresses(current, addresses []string, remove bool) []string {
	seen := make(map[string]bool, len(addresses)+len(current))
	next := make([]string, 0, len(current)+len(addresses))
	if remove {
		for _, address := range addresses {
			seen[networkAddressKey(address)] = true
		}
		for _, address := range current {
			if !seen[networkAddressKey(address)] {
				next = append(next, address)
			}
		}
		return next
	}
	for _, list := range [][]string{current, addresses} {
		for _, address := range list {
			key := networkAddressKey(address)
			if !seen[key] {
				next = append(next, address)
				seen[key] = true
			}
		}
	}
	return next
}

func networkAddressKey(value string) string {
	if ip, err := netip.ParseAddr(value); err == nil {
		return netip.PrefixFrom(ip, ip.BitLen()).String()
	}
	if prefix, err := netip.ParsePrefix(value); err == nil {
		return prefix.Masked().String()
	}
	return value
}

func (a *App) newWorkspaceNetworkEgressCmd() *cobra.Command {
	var clear bool
	cmd := &cobra.Command{
		Use:     "use-egress [workspace] [egress] [dest-cidr...]",
		Short:   "Set or clear the workspace egress rule",
		Example: "  kibo ws network use-egress\n  kibo ws network use-egress wks_123 egr_123 0.0.0.0/0 --no-input --json",
		Args:    cobra.ArbitraryArgs,
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "Clear the egress rule")
	a.configureNetworkEdit(cmd, func(args []string) (workspaceNetworkEdit, error) {
		edit := workspaceNetworkEdit{ref: firstArg(args), adding: !clear}
		if isNetworkAddressArg(edit.ref) {
			return edit, addressNotWorkspaceError(edit.ref)
		}
		resourceArgs := args[min(len(args), 1):]
		if clear && len(resourceArgs) > 0 {
			return edit, usageError("--clear cannot be combined with an egress or destination CIDRs")
		}
		if !a.isInteractive() && strings.TrimSpace(edit.ref) == "" {
			return edit, missingWorkspaceRef()
		}
		ref := strings.TrimSpace(firstArg(resourceArgs))
		destinations := resourceArgs[min(len(resourceArgs), 1):]
		if !clear && ref == "" && (len(resourceArgs) > 0 || !a.isInteractive()) {
			return edit, missingNetworkRef("egress")
		}
		if !clear && len(destinations) == 0 && !a.isInteractive() {
			return edit, usageErrorWithHint("Pass destination CIDRs, for example 0.0.0.0/0.", "network use-egress requires at least one destination CIDR")
		}
		if err := validateEgressDestinations(destinations); err != nil {
			return edit, err
		}
		var note string
		edit.after = func() {
			if note != "" {
				_, _ = fmt.Fprintln(a.stderr, note)
			}
		}
		edit.apply = func(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, params *kibotos.WorkspaceNetworkInput) error {
			if clear {
				for _, rule := range params.Resolvers {
					if rule.Path.Type == "egress" && slices.ContainsFunc(params.Egresses, func(e kibotos.NetworkEgressRule) bool { return e.EgressID == rule.Path.EgressID }) {
						return &CLIError{
							ExitCode: ExitError,
							Code:     "invalid_state",
							Message:  fmt.Sprintf("resolver %s routes DNS through egress %s", rule.ResolverID, rule.Path.EgressID),
							Hint: fmt.Sprintf("Clear it first with `kibo ws network use-resolver %[1]s --clear`, or route it directly with `kibo ws network use-resolver %[1]s %[2]s`.",
								ws.ID, rule.ResolverID),
						}
					}
				}
				params.Egresses = nil
				return nil
			}
			id, item, err := a.resolveEgress(ctx, client, ref, ws.Zone, "Select an egress:")
			if err != nil {
				return err
			}
			if ws.Zone != "" {
				if item == nil {
					if item, err = client.Egresses.Get(ctx, id); err != nil {
						return err
					}
				}
				if err := networkZoneMismatch("egress", item.ID, item.Name, item.Zone, ws); err != nil {
					return err
				}
			}
			if len(destinations) == 0 {
				if item == nil {
					if item, err = client.Egresses.Get(ctx, id); err != nil {
						return err
					}
				}
				def, noIPv6 := defaultEgressDestinations(item)
				if noIPv6 {
					_, _ = fmt.Fprintf(a.stderr, "%s has no IPv6 tunnel address, so IPv6 destinations stay on the direct path.\n", resourceLabel(item.ID, item.Name))
				}
				raw, err := a.prompter().Input("Destination CIDRs (comma-separated)", def, func(raw string) error {
					return validateEgressDestinations(splitDestinationCIDRs(raw))
				})
				if err != nil {
					return err
				}
				destinations = splitDestinationCIDRs(raw)
			}
			var previous string
			if len(params.Egresses) > 0 {
				previous = params.Egresses[0].EgressID
			}
			params.Egresses = []kibotos.NetworkEgressRule{{EgressID: id, Destinations: destinations}}
			if previous != "" && previous != id {
				params.Resolvers, note = followEgress(params.Resolvers, previous, id)
			}
			return nil
		}
		return edit, nil
	})
	return cmd
}

// followEgress moves resolvers that route DNS through the previous egress to
// the new one. It returns a copy and the notice to print after saving, or ""
// when nothing moved.
func followEgress(resolvers []kibotos.NetworkResolverRule, previous, next string) ([]kibotos.NetworkResolverRule, string) {
	if previous == "" || previous == next {
		return resolvers, ""
	}
	moved := slices.Clone(resolvers)
	var note string
	for i, rule := range moved {
		if rule.Path.Type == "egress" && rule.Path.EgressID == previous {
			moved[i].Path.EgressID = next
			note = fmt.Sprintf("Resolver %s now routes DNS through egress %s.", rule.ResolverID, next)
		}
	}
	return moved, note
}

// networkZoneMismatch rejects an egress or resolver outside the workspace's zone.
func networkZoneMismatch(kind, id, name, zone string, ws *kibotos.Workspace) error {
	if ws.Zone == "" || zone == "" || zone == ws.Zone {
		return nil
	}
	return &CLIError{
		ExitCode: ExitUsage,
		Code:     "zone_mismatch",
		Message: fmt.Sprintf("%s %s is in zone %s, but workspace %s is in %s",
			kind, resourceLabel(id, name), zone, resourceLabel(ws.ID, ws.Name), ws.Zone),
	}
}

// defaultEgressDestinations returns the destinations offered when none are
// given: IPv6 is included only when the egress can carry it. noIPv6 is true for
// a WireGuard egress without an IPv6 tunnel address, which the caller reports.
func defaultEgressDestinations(e *kibotos.Egress) (def string, noIPv6 bool) {
	const both, v4 = "0.0.0.0/0, ::/0", "0.0.0.0/0"
	switch e.Protocol {
	case kibotos.EgressProtocolSocks5, kibotos.EgressProtocolShadowsocks:
		return both, false
	case kibotos.EgressProtocolWireGuard:
		if e.WireGuard != nil {
			for _, address := range e.WireGuard.Addresses {
				if prefix, err := netip.ParsePrefix(address); err == nil && prefix.Addr().Is6() {
					return both, false
				}
				if ip, err := netip.ParseAddr(address); err == nil && ip.Is6() {
					return both, false
				}
			}
		}
		return v4, true
	}
	return v4, false
}

func splitDestinationCIDRs(raw string) []string {
	values := strings.Split(raw, ",")
	for i := range values {
		values[i] = strings.TrimSpace(values[i])
	}
	return values
}

func validateEgressDestinations(values []string) error {
	if len(values) > 256 {
		return usageError("network use-egress accepts up to 256 destinations")
	}
	for _, value := range values {
		if _, err := netip.ParsePrefix(value); err != nil {
			return usageError("invalid destination CIDR %q", value)
		}
	}
	return nil
}

func (a *App) newWorkspaceNetworkResolverCmd() *cobra.Command {
	var clear, viaEgress bool
	cmd := &cobra.Command{
		Use:     "use-resolver [workspace] [resolver]",
		Short:   "Set or clear the workspace DNS resolver rule",
		Example: "  kibo ws network use-resolver\n  kibo ws network use-resolver wks_123 rsv_123 --via-egress --no-input --json",
		Args:    cobra.MaximumNArgs(2),
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "Clear the resolver rule")
	cmd.Flags().BoolVar(&viaEgress, "via-egress", false, "Route DNS through the workspace's configured egress")
	a.configureNetworkEdit(cmd, func(args []string) (workspaceNetworkEdit, error) {
		edit := workspaceNetworkEdit{ref: firstArg(args), adding: !clear}
		if isNetworkAddressArg(edit.ref) {
			return edit, addressNotWorkspaceError(edit.ref)
		}
		if clear && (viaEgress || len(args) > 1) {
			return edit, usageError("--clear cannot be combined with a resolver or --via-egress")
		}
		if strings.TrimSpace(edit.ref) == "" && !a.isInteractive() {
			return edit, missingWorkspaceRef()
		}
		var ref string
		if len(args) > 1 {
			ref = strings.TrimSpace(args[1])
		}
		if !clear && ref == "" && (len(args) > 1 || !a.isInteractive()) {
			return edit, missingNetworkRef("resolver")
		}
		edit.apply = func(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, params *kibotos.WorkspaceNetworkInput) error {
			if clear {
				params.Resolvers = nil
				return nil
			}
			route := kibotos.NetworkResolverPath{Type: "direct"}
			if viaEgress {
				if len(params.Egresses) != 1 {
					return usageErrorWithHint(fmt.Sprintf("Configure one egress first with `kibo ws network use-egress %s <egress> <dest-cidr>`.", ws.ID), "--via-egress requires one configured workspace egress")
				}
				route = kibotos.NetworkResolverPath{Type: "egress", EgressID: params.Egresses[0].EgressID}
			}
			id, item, err := a.resolveResolver(ctx, client, ref, ws.Zone, "Select a resolver:")
			if err != nil {
				return err
			}
			if ws.Zone != "" {
				if item == nil {
					if item, err = client.Resolvers.Get(ctx, id); err != nil {
						return err
					}
				}
				if err := networkZoneMismatch("resolver", item.ID, item.Name, item.Zone, ws); err != nil {
					return err
				}
			}
			params.Resolvers = []kibotos.NetworkResolverRule{{ResolverID: id, Path: route}}
			return nil
		}
		return edit, nil
	})
	return cmd
}
