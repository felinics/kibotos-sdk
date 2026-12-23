package kibotos

import (
	"context"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/rpc/kibotos/ctrl/v1"
)

func TestDesktopActions(t *testing.T) {
	f := newFake(t)
	d := f.ws.Desktop
	for name, tt := range map[string]struct {
		call func(context.Context) error
		want string
	}{
		"Move":        {func(ctx context.Context) error { return d.Move(ctx, 0, 7) }, `{"actions":[{"movePointer":{"position":{"y":7}}}]}`},
		"Click":       {func(ctx context.Context) error { return d.Click(ctx, 5, 6) }, `{"actions":[{"clickPointer":{"button":1,"count":1,"position":{"x":5,"y":6}}}]}`},
		"DoubleClick": {func(ctx context.Context) error { return d.DoubleClick(ctx, 5, 6) }, `{"actions":[{"clickPointer":{"button":1,"count":2,"position":{"x":5,"y":6}}}]}`},
		"RightClick":  {func(ctx context.Context) error { return d.RightClick(ctx, 5, 6) }, `{"actions":[{"clickPointer":{"button":3,"count":1,"position":{"x":5,"y":6}}}]}`},
		"Drag": {func(ctx context.Context) error { return d.Drag(ctx, Point{1, 2}, Point{3, 4}) }, `{"actions":[
			{"pressPointer":{"button":1,"position":{"x":1,"y":2}}},{"movePointer":{"position":{"x":3,"y":4}}},{"releasePointer":{"button":1,"position":{"x":3,"y":4}}}]}`},
		"Scroll":         {func(ctx context.Context) error { return d.Scroll(ctx, 1, 2, ScrollDown, 3) }, `{"actions":[{"scrollPointer":{"direction":2,"amount":3,"position":{"x":1,"y":2}}}]}`},
		"Type":           {func(ctx context.Context) error { return d.Type(ctx, "héllo") }, `{"actions":[{"typeText":{"text":"héllo"}}]}`},
		"Press":          {func(ctx context.Context) error { return d.Press(ctx, "ctrl", "c") }, `{"actions":[{"pressKeys":{"keys":["ctrl","c"]}}]}`},
		"WriteClipboard": {func(ctx context.Context) error { return d.WriteClipboard(ctx, "x") }, `{"actions":[{"writeClipboard":{"text":"x"}}]}`},
		"where the pointer is": {func(ctx context.Context) error {
			_, err := d.Perform(ctx, MouseClick{Button: MouseButtonMiddle}, Pause{1500 * time.Microsecond}, MouseUp{})
			return err
		}, `{"actions":[{"clickPointer":{"button":2,"count":1}},{"wait":{"durationMs":2}},{"releasePointer":{"button":1}}]}`},
	} {
		if err := tt.call(t.Context()); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var want ctrlv1.PerformActionsRequest
		if err := protojson.Unmarshal([]byte(tt.want), &want); err != nil {
			t.Fatal(name, err)
		}
		if got := (&ctrlv1.PerformActionsRequest{Actions: f.actions}); !proto.Equal(got, &want) {
			t.Errorf("%s sent %v, want %v", name, got, &want)
		}
	}
}

func TestDesktopPerform(t *testing.T) {
	f := newFake(t)
	for _, action := range []DesktopAction{
		nil, MouseMove{Point{-1, 0}}, MouseClick{Button: "side"}, MouseClick{Count: -1}, MouseScroll{}, Pause{-time.Second},
	} {
		if _, err := f.ws.Desktop.Perform(t.Context(), action); err == nil {
			t.Errorf("%#v was accepted", action)
		}
	}
	if n := f.called("PerformActions"); n != 0 {
		t.Errorf("%d calls with invalid actions", n)
	}
	// A pause counts on top of the time an attempt has.
	f.ws.client.timeout = 200 * time.Millisecond
	if at, err := f.ws.Desktop.Perform(t.Context(), Pause{400 * time.Millisecond}); err != nil || at != (Point{3, 4}) {
		t.Errorf("Perform = %v, %v", at, err)
	}
	before := f.called("PerformActions")
	if err := f.ws.Desktop.Type(t.Context(), "break"); !IsConnectionError(err) {
		t.Errorf("Type = %v", err)
	}
	if n := f.called("PerformActions") - before; n != 1 {
		t.Errorf("typed %d times", n)
	}
	shot, err := f.ws.Desktop.Screenshot(t.Context())
	if err != nil || shot.Format != "png" || shot.Width != 1280 || shot.Height != 800 || string(shot.Image) != "png" {
		t.Errorf("Screenshot = %+v, %v", shot, err)
	}
}
