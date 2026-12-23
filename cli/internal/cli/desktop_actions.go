package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

// addDesktopActions adds the commands that see and control the desktop.
func (a *App) addDesktopActions(desktop *cobra.Command) {
	desktop.AddCommand(a.newDesktopScreenshotCmd(), a.newDesktopClickCmd(), a.newDesktopTypeCmd(), a.newDesktopPressCmd())
}

func (a *App) newDesktopScreenshotCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "screenshot [workspace] [local-file|-]",
		Short:   "Save a picture of the desktop",
		Example: "  kibo desktop screenshot\n  kibo desktop screenshot dev ./screen.png\n  kibo desktop screenshot wks_123 - --no-input > screen.png",
		Args:    cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			const name = "screenshot.png"
			if a.printer().IsJSON() && len(args) > 1 && args[1] == "-" {
				return usageErrorWithHint("Pass a local destination file to use --json.", "desktop screenshot cannot combine JSON output with a stdout download")
			}
			target := fileArgument{
				label:        "Local file (- for stdout)",
				defaultValue: func([]string) string { return "./" + name },
				normalize:    func(_ []string, v string) (string, error) { return localDownloadPath(v, name) },
				onDefault: func(_ string, _ []string, local string) error {
					return a.confirmDefaultOverwrite(local, "", name)
				},
			}
			return a.runFileCommand(cmd.Context(), "desktop screenshot", firstArg(args), args[min(len(args), 1):], []fileArgument{target},
				func(ctx context.Context, ws *kibotos.Workspace, paths []string) error {
					shot, err := ws.Desktop.Screenshot(ctx)
					if err != nil {
						return err
					}
					p, local := a.printer(), paths[0]
					if local == "-" {
						_, err := p.Out.Write(shot.Image)
						return err
					}
					dir, err := os.OpenRoot(filepath.Dir(local))
					if err != nil {
						return err
					}
					defer dir.Close()
					if _, err := saveDownload(dir, filepath.Base(local), strings.NewReader(string(shot.Image)), 0); err != nil {
						return err
					}
					if p.IsJSON() {
						return p.JSON(map[string]any{
							"workspace_id": ws.ID, "local_path": local, "format": shot.Format,
							"width": shot.Width, "height": shot.Height, "size_bytes": len(shot.Image),
						})
					}
					return p.ID(local)
				})
		},
	}
}

func (a *App) newDesktopClickCmd() *cobra.Command {
	var button string
	var double bool
	cmd := &cobra.Command{
		Use:     "click [workspace] [x] [y]",
		Short:   "Click a position of the desktop",
		Long:    "Click a position of the desktop. Positions are pixels from the upper left corner of a screenshot.",
		Example: "  kibo desktop click dev 640 360\n  kibo desktop click wks_123 640 360 --button right --no-input --json",
		Args:    cobra.MaximumNArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch button {
			case "left", "middle", "right":
			default:
				return usageError("invalid --button %q: must be left, middle, or right", button)
			}
			click := kibotos.MouseClick{Button: kibotos.MouseButton(button), Count: 1}
			if double {
				click.Count = 2
			}
			position := func(label string) fileArgument {
				return fileArgument{label: label, normalize: func(_ []string, v string) (string, error) {
					if n, err := strconv.Atoi(v); err != nil || n < 0 {
						return "", usageError("%s must be a whole number of pixels, not %q", label, v)
					}
					return v, nil
				}}
			}
			return a.runDesktopAction(cmd, args, []fileArgument{position("X position"), position("Y position")}, func(values []string) []kibotos.DesktopAction {
				x, _ := strconv.Atoi(values[0])
				y, _ := strconv.Atoi(values[1])
				click.At = &kibotos.Point{X: x, Y: y}
				return []kibotos.DesktopAction{click}
			})
		},
	}
	cmd.Flags().StringVar(&button, "button", "left", "Mouse button: left, middle, or right")
	cmd.Flags().BoolVar(&double, "double", false, "Click twice")
	return cmd
}

func (a *App) newDesktopTypeCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "type [workspace] [text]",
		Short:   "Type a text on the desktop",
		Example: "  kibo desktop type dev 'hello world'",
		Args:    cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runDesktopAction(cmd, args, []fileArgument{{label: "Text"}}, func(values []string) []kibotos.DesktopAction {
				return []kibotos.DesktopAction{kibotos.TypeText{Text: values[0]}}
			})
		},
	}
}

func (a *App) newDesktopPressCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "press [workspace] [key...]",
		Short:   "Press keys on the desktop",
		Long:    "Press keys on the desktop, one after another. Join keys with + to press them together, such as ctrl+c.",
		Example: "  kibo desktop press dev Return\n  kibo desktop press dev ctrl+a Delete",
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, arg := range args[min(len(args), 1):] {
				if arg != "" && strings.HasPrefix("+"+arg+"+", "++") || strings.Contains(arg, "++") || strings.HasSuffix(arg, "+") {
					return usageErrorWithHint("Join key names with +, for example ctrl+c. The key itself is called plus.", "invalid key %q", arg)
				}
			}
			return a.runDesktopAction(cmd, args, []fileArgument{{label: "Keys, for example ctrl+c"}}, func(values []string) []kibotos.DesktopAction {
				var actions []kibotos.DesktopAction
				for _, value := range values {
					actions = append(actions, kibotos.KeyPress{Keys: strings.Split(value, "+")})
				}
				return actions
			})
		},
	}
}

// runDesktopAction resolves the workspace and the arguments, carries out the
// actions, and reports where the pointer is afterwards.
func (a *App) runDesktopAction(cmd *cobra.Command, args []string, required []fileArgument, actions func([]string) []kibotos.DesktopAction) error {
	return a.runFileCommand(cmd.Context(), "desktop "+cmd.Name(), firstArg(args), args[min(len(args), 1):], required,
		func(ctx context.Context, ws *kibotos.Workspace, values []string) error {
			pointer, err := ws.Desktop.Perform(ctx, actions(values)...)
			if err != nil {
				return err
			}
			p := a.printer()
			if p.IsJSON() {
				return p.JSON(map[string]any{"workspace_id": ws.ID, "pointer": map[string]int{"x": pointer.X, "y": pointer.Y}})
			}
			if p.IsQuiet() {
				return p.ID(ws.ID)
			}
			return p.Details([]output.KV{{Key: "Workspace", Value: ws.ID}, {Key: "Pointer", Value: fmt.Sprintf("%d, %d", pointer.X, pointer.Y)}})
		})
}
