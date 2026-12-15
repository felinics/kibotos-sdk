package cli

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

func (a *App) resolveCommandWorkspace(ctx context.Context, ref string, filter func(kibotos.Workspace) bool, emptyMessage, title string) (*kibotos.Client, string, *kibotos.Workspace, error) {
	if strings.TrimSpace(ref) == "" && !a.isInteractive() {
		return nil, "", nil, missingWorkspaceRef()
	}
	client, _, err := a.requireClient()
	if err != nil {
		return nil, "", nil, err
	}
	id, ws, err := a.resolveWorkspace(ctx, client, ref, filter, emptyMessage, title)
	return client, id, ws, err
}

func (a *App) resolveAvailableWorkspace(ctx context.Context, ref string) (*kibotos.Client, string, error) {
	client, id, _, err := a.resolveCommandWorkspace(ctx, ref, func(w kibotos.Workspace) bool {
		return w.Status == kibotos.WorkspaceStatusAvailable
	}, "no available workspaces found", "Select an available workspace:")
	return client, id, err
}

func isAvailableWorkspace(w kibotos.Workspace) bool {
	return w.Status == kibotos.WorkspaceStatusAvailable
}

func stoppedOrAvailableWorkspace(w kibotos.Workspace) bool {
	return stoppedWorkspace(w) || isAvailableWorkspace(w)
}

func stoppedWorkspace(w kibotos.Workspace) bool {
	return w.Status == kibotos.WorkspaceStatusStopped
}

func optionalIntFlag(cmd *cobra.Command, name string, value, low, high int) (*int, error) {
	if !cmd.Flags().Changed(name) {
		return nil, nil
	}
	if value < low || value > high {
		return nil, usageError("--%s must be between %d and %d", name, low, high)
	}
	return &value, nil
}

func workspaceVolumes(ws *kibotos.Workspace) []kibotos.WorkspaceVolume {
	if ws.Volumes == nil && ws.Volume != nil {
		return []kibotos.WorkspaceVolume{*ws.Volume}
	}
	return ws.Volumes
}

func parseCreateVolumes(values []string) ([]kibotos.WorkspaceVolumeInput, string, error) {
	if len(values) == 1 && !strings.Contains(values[0], ":") {
		volume := strings.TrimSpace(values[0])
		if volume == "" {
			return nil, "", usageError("--volume cannot be empty")
		}
		return nil, volume, nil
	}
	volumes, err := parseVolumeBindings(values)
	return volumes, "", err
}

func parseVolumeBindings(values []string) ([]kibotos.WorkspaceVolumeInput, error) {
	volumes := make([]kibotos.WorkspaceVolumeInput, 0, len(values))
	ids, paths := map[string]bool{}, map[string]bool{}
	for _, value := range values {
		id, rawMount, ok := strings.Cut(value, ":")
		id = strings.TrimSpace(id)
		if !ok || id == "" {
			return nil, usageError("invalid volume binding %q: expected vol_id:/path", value)
		}
		if err := validateMountPath(rawMount, "mount path"); err != nil {
			return nil, err
		}
		mount := cleanMountPath(rawMount)
		if ids[id] || paths[mount] {
			return nil, usageError("duplicate volume ID or mount path in %q", value)
		}
		ids[id], paths[mount] = true, true
		volumes = append(volumes, kibotos.WorkspaceVolumeInput{ID: id, MountPath: mount})
	}
	return volumes, nil
}

func splitPackCSV(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
}

func validatePackCSV(value string) error {
	_, err := parsePackSelectors(splitPackCSV(value))
	return err
}

func (a *App) newWorkspaceResizeCmd() *cobra.Command {
	var vcpus int
	var memoryRaw, diskRaw string
	var restart, wait, noWait bool
	var waitTimeout string
	cmd := &cobra.Command{
		Use:     "resize [id-or-name]",
		Short:   "Change CPU or memory or grow the root disk of a workspace",
		Example: "  kibo ws resize\n  kibo ws resize wks_123 --vcpus 4 --memory 8Gi --disk 40Gi --restart --no-input --json",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			hasResources := cmd.Flags().Changed("vcpus") || cmd.Flags().Changed("memory") || cmd.Flags().Changed("disk")
			if !hasResources && !a.isInteractive() {
				return usageErrorWithHint("Pass at least one of --vcpus, --memory or --disk.", "no resources specified")
			}
			var resources kibotos.WorkspaceResourcesInput
			var err error
			if cmd.Flags().Changed("vcpus") {
				if err := validateVCPUs(vcpus); err != nil {
					return err
				}
				resources.VCPUs = vcpus
			}
			if cmd.Flags().Changed("memory") {
				if resources.MemoryMiB, err = parseWorkspaceMemoryMiB(memoryRaw); err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("disk") {
				if resources.DiskMiB, err = parseWorkspaceDiskMiB(diskRaw); err != nil {
					return err
				}
			}
			shouldWait, timeout, err := resolveRestartWait(cmd, wait, noWait, waitTimeout)
			if err != nil {
				return err
			}
			opts := transitionOptions{Restart: restart, Wait: shouldWait, Timeout: timeout}
			ctx := cmd.Context()
			client, id, picked, err := a.resolveCommandWorkspace(ctx, firstArg(args), func(w kibotos.Workspace) bool {
				return stoppedOrAvailableWorkspace(w) || w.Status == kibotos.WorkspaceStatusFailed
			}, "no available, stopped, or failed workspaces found to resize", "Select a workspace to resize:")
			if err != nil {
				return err
			}
			// The comparison with the current configuration needs the workspace.
			picked, err = workspaceState(ctx, client, id, picked, true)
			if err != nil {
				return err
			}
			request := resources
			if !hasResources {
				request, err = a.promptResize(picked.Resources)
				if err != nil {
					return err
				}
			}
			request, err = resizeChanges(picked.Resources, request)
			if err != nil {
				return err
			}
			if request == (kibotos.WorkspaceResourcesInput{}) {
				_, _ = fmt.Fprintf(a.stderr, "No resource changes for %s; nothing to apply.\n", resourceLabel(picked.ID, picked.Name))
				return a.renderWorkspace(picked)
			}
			ws, err := a.withStoppedWorkspace(ctx, client, picked, workspaceChange{Action: "resize"}, opts, func() (*kibotos.Workspace, error) {
				return client.Workspaces.Update(ctx, id, kibotos.UpdateWorkspaceRequest{Resources: &request})
			})
			if err != nil {
				return err
			}
			return a.renderWorkspace(ws)
		},
	}
	cmd.Flags().IntVar(&vcpus, "vcpus", 0, "New vCPU count")
	cmd.Flags().StringVar(&memoryRaw, "memory", "", "New memory size (e.g. 4Gi, 4096; bare integer is MiB)")
	cmd.Flags().StringVar(&diskRaw, "disk", "", "New root disk size, grow only (e.g. 40Gi, 40960; bare integer is MiB)")
	cmd.Flags().BoolVar(&restart, "restart", false, "If the workspace is running, stop it, apply the resize, and start it again")
	addWaitFlags(cmd, &wait, &noWait, &waitTimeout, "the restarted workspace reaches available")
	return cmd
}

// resizeChanges drops the fields that already match the current configuration
// and rejects a root disk smaller than the current one.
func resizeChanges(current kibotos.WorkspaceResources, req kibotos.WorkspaceResourcesInput) (kibotos.WorkspaceResourcesInput, error) {
	if req.DiskMiB != 0 && current.DiskMiB != 0 && req.DiskMiB < current.DiskMiB {
		return req, usageErrorWithHint("The root disk can only grow.", "--disk must be at least the current root disk size (%s)", formatMiB(current.DiskMiB))
	}
	if req.VCPUs == current.VCPUs {
		req.VCPUs = 0
	}
	if req.MemoryMiB == current.MemoryMiB {
		req.MemoryMiB = 0
	}
	if req.DiskMiB == current.DiskMiB {
		req.DiskMiB = 0
	}
	return req, nil
}

// formatMiB renders whole GiB as NGi and anything else as NMi.
func formatMiB(mib int) string {
	if mib > 0 && mib%1024 == 0 {
		return fmt.Sprintf("%dGi", mib/1024)
	}
	return fmt.Sprintf("%dMi", mib)
}

// promptResize asks for the three resource values with the current ones as
// defaults and returns the requested values; the caller drops unchanged fields.
func (a *App) promptResize(current kibotos.WorkspaceResources) (kibotos.WorkspaceResourcesInput, error) {
	var req kibotos.WorkspaceResourcesInput
	input, err := a.prompter().Input("vCPUs", strconv.Itoa(current.VCPUs), func(raw string) error {
		value, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || value < minVCPUs || value > maxVCPUs {
			return fmt.Errorf("enter an integer between %d and %d", minVCPUs, maxVCPUs)
		}
		return nil
	})
	if err != nil {
		return req, err
	}
	req.VCPUs, _ = strconv.Atoi(strings.TrimSpace(input))
	if req.MemoryMiB, err = a.promptSize("Memory", current.MemoryMiB, parseWorkspaceMemoryMiB); err != nil {
		return req, err
	}
	validateDisk := func(raw string) (int, error) {
		mib, err := parseWorkspaceDiskMiB(raw)
		if err != nil {
			return 0, err
		}
		if _, err := resizeChanges(current, kibotos.WorkspaceResourcesInput{DiskMiB: mib}); err != nil {
			return 0, err
		}
		return mib, nil
	}
	req.DiskMiB, err = a.promptSize("Root disk (grow only)", current.DiskMiB, validateDisk)
	return req, err
}

func (a *App) promptSize(label string, current int, parse func(string) (int, error)) (int, error) {
	def := ""
	if current > 0 {
		def = formatMiB(current)
	}
	input, err := a.prompter().Input(label, def, func(raw string) error {
		_, err := parse(raw)
		return err
	})
	if err != nil {
		return 0, err
	}
	return parse(input)
}

func (a *App) newWorkspaceMetricsCmd() *cobra.Command {
	var start, end string
	cmd := &cobra.Command{
		Use:   "metrics [id-or-name]",
		Short: "Read host and guest resource metrics",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var options kibotos.WorkspaceMetricsOptions
			var err error
			if cmd.Flags().Changed("start") {
				options.Start, err = time.Parse(time.RFC3339, start)
				if err != nil {
					return usageError("--start must be an RFC3339 timestamp")
				}
			}
			if cmd.Flags().Changed("end") {
				options.End, err = time.Parse(time.RFC3339, end)
				if err != nil {
					return usageError("--end must be an RFC3339 timestamp")
				}
			}
			if !options.Start.IsZero() && !options.End.IsZero() && !options.Start.Before(options.End) {
				return usageError("--start must be before --end")
			}
			ctx := cmd.Context()
			client, id, _, err := a.resolveCommandWorkspace(ctx, firstArg(args), nil, "", "")
			if err != nil {
				return err
			}
			metrics, err := client.Workspaces.GetMetrics(ctx, id, &options)
			if err != nil {
				return err
			}
			p := a.printer()
			if p.IsJSON() {
				return p.JSON(metrics)
			}
			if p.IsQuiet() {
				return p.ID(id)
			}
			if err := p.Details([]output.KV{{Key: "Step (seconds)", Value: fmt.Sprint(metrics.StepSeconds)}, {Key: "Earliest available", Value: optionalFileTime(metrics.EarliestTime)}}); err != nil {
				return err
			}
			rows := make([][]string, 0, len(metrics.Host)+len(metrics.Guest))
			for _, m := range metrics.Host {
				rows = append(rows, []string{m.Time.Format(time.RFC3339), "host", optionalMetric(m.CPUCores), optionalMetric(m.MemoryBytes), "-"})
			}
			for _, m := range metrics.Guest {
				rows = append(rows, []string{m.Time.Format(time.RFC3339), "guest", fmt.Sprint(m.CPUUsedPercent), fmt.Sprint(m.MemoryUsedBytes), fmt.Sprint(m.DiskUsedBytes)})
			}
			return p.Table([]string{"TIME", "SOURCE", "CPU (HOST CORES/GUEST %)", "MEMORY BYTES", "DISK USED BYTES"}, rows)
		},
	}
	cmd.Flags().StringVar(&start, "start", "", "Interval start in RFC3339 format")
	cmd.Flags().StringVar(&end, "end", "", "Interval end in RFC3339 format")
	return cmd
}

func optionalMetric[T int64 | float64](value *T) string {
	if value == nil {
		return "-"
	}
	return fmt.Sprint(*value)
}

func networkApplied(ws *kibotos.Workspace) bool {
	return ws.Network.Applied != nil && *ws.Network.Applied
}

func sameNetworkPolicy(left, right kibotos.WorkspaceNetwork) bool {
	return left.Mode == right.Mode &&
		slices.Equal(left.Allow, right.Allow) &&
		slices.Equal(left.Deny, right.Deny) &&
		slices.Equal(left.Resolvers, right.Resolvers) &&
		slices.EqualFunc(left.Egresses, right.Egresses, func(a, b kibotos.NetworkEgressRule) bool {
			return a.EgressID == b.EgressID && slices.Equal(a.Destinations, b.Destinations)
		})
}

func parseWorkspaceNetwork(allow, deny, egresses, resolvers []string) (kibotos.WorkspaceNetworkInput, error) {
	params := kibotos.WorkspaceNetworkInput{Allow: allow, Deny: deny}
	if err := validateNetworkAddresses(allow, "--allow"); err != nil {
		return params, err
	}
	if err := validateNetworkAddresses(deny, "--deny"); err != nil {
		return params, err
	}
	if len(egresses) > 1 || len(resolvers) > 1 {
		return params, usageError("a policy supports at most one --egress and one --resolver")
	}
	if len(egresses) == 1 {
		id, rawDestinations, ok := strings.Cut(egresses[0], "=")
		if !ok || id == "" || rawDestinations == "" {
			return params, usageError("--egress must be egress_id=IP_OR_CIDR[,IP_OR_CIDR...]")
		}
		destinations := strings.Split(rawDestinations, ",")
		if len(destinations) > 256 {
			return params, usageError("--egress accepts up to 256 destinations")
		}
		if err := validateNetworkAddresses(destinations, "--egress"); err != nil {
			return params, err
		}
		params.Egresses = []kibotos.NetworkEgressRule{{EgressID: id, Destinations: destinations}}
	}
	if len(resolvers) == 1 {
		id, egress, useEgress := strings.Cut(resolvers[0], "=")
		if id == "" {
			return params, usageError("--resolver requires a resolver ID")
		}
		path := kibotos.NetworkResolverPath{Type: "direct"}
		if useEgress {
			if len(params.Egresses) == 0 || params.Egresses[0].EgressID != egress {
				return params, usageError("--resolver must use the egress selected by --egress")
			}
			path = kibotos.NetworkResolverPath{Type: "egress", EgressID: egress}
		}
		params.Resolvers = []kibotos.NetworkResolverRule{{ResolverID: id, Path: path}}
	}
	return params, nil
}

func validateNetworkAddresses(values []string, flag string) error {
	for _, value := range values {
		if ip, err := netip.ParseAddr(value); err == nil && ip.Zone() == "" {
			continue
		}
		if _, err := netip.ParsePrefix(value); err != nil {
			return usageError("%s requires IP addresses or CIDRs, got %q", flag, value)
		}
	}
	return nil
}
