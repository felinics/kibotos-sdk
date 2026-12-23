//go:build e2e

package e2e

import (
	"bytes"
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

// desktopPack returns the Pack that was asked for, or one of the platform that
// looks like it has a desktop.
func desktopPack(t *testing.T) string {
	t.Helper()
	if pack := os.Getenv("KIBOTOS_E2E_DESKTOP_PACK"); pack != "" {
		return pack
	}
	named := ""
	for pack, err := range client.Packs.Iter(t.Context(), kibotos.ListPacksRequest{}) {
		need(t, err)
		has := func(text string) bool { return strings.Contains(strings.ToLower(text), "desktop") }
		switch {
		case pack.Owner != kibotos.CatalogOwnerPlatform:
		case slices.ContainsFunc(pack.ProvidedCapabilities, has):
			return pack.ID
		case named == "" && (has(pack.ID) || has(pack.DisplayName)):
			named = pack.ID
		}
	}
	if named == "" {
		t.Skip("SKIP: no Pack of the platform has a desktop, set KIBOTOS_E2E_DESKTOP_PACK")
	}
	return named
}

func TestDesktop(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	pack := desktopPack(t)
	t.Log("the desktop comes from the Pack", pack)
	ws := newWorkspace(t, func(req *kibotos.CreateWorkspaceRequest) {
		req.Packs, req.Resources = []kibotos.PackRef{{ID: pack}}, kibotos.Resources{Vcpus: 2, MemoryMib: 4096}
	})
	d := ws.Desktop
	var shot *kibotos.Screenshot
	eventually(t, "the start of the desktop", func() bool {
		var err error
		shot, err = d.Screenshot(ctx)
		return err == nil
	})
	picture, err := png.Decode(bytes.NewReader(shot.Image))
	need(t, err)
	check(t, shot.Format == "png" && picture.Bounds().Dx() == shot.Width && picture.Bounds().Dy() == shot.Height && shot.Width > 0,
		"%s of %dx%d, the picture has %v", shot.Format, shot.Width, shot.Height, picture.Bounds())

	need(t, d.Move(ctx, 10, 20))
	at, err := d.Perform(ctx, kibotos.Pause{Duration: 2500 * time.Millisecond}, kibotos.MouseDown{}, kibotos.MouseUp{})
	check(t, err == nil && at == kibotos.Point{X: 10, Y: 20}, "the pointer is at %v, %v", at, err)
	need(t, d.Click(ctx, 320, 180))
	need(t, d.DoubleClick(ctx, 320, 180))
	need(t, d.RightClick(ctx, 320, 180))
	need(t, d.Drag(ctx, kibotos.Point{X: 100, Y: 100}, kibotos.Point{X: 200, Y: 150}))
	need(t, d.Scroll(ctx, 320, 180, kibotos.ScrollDown, 40))
	// Typed one by one, this takes about 20 seconds on a real desktop.
	need(t, d.Type(ctx, strings.Repeat("Hello, world! ", 107)+"世界 é"))
	need(t, d.Press(ctx, "Ctrl", "a"))
	need(t, d.Press(ctx, "Escape"))
	need(t, d.WriteClipboard(ctx, "copied"))
	check(t, d.Press(ctx, "no such key") != nil, "an unknown key was pressed")
	at, err = d.Perform(ctx, kibotos.MouseClick{At: &kibotos.Point{X: 5, Y: 6}, Button: kibotos.MouseButtonMiddle})
	check(t, err == nil && at == kibotos.Point{X: 5, Y: 6}, "the pointer is at %v, %v", at, err)
}
