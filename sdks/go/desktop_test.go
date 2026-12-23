package kibotos

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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
		if got := (&ctrlv1.PerformActionsRequest{Actions: f.performed[len(f.performed)-1]}); !proto.Equal(got, &want) {
			t.Errorf("%s sent %v, want %v", name, got, &want)
		}
	}
}

// What is too much for one action or request is split.
func TestDesktopSplits(t *testing.T) {
	f := newFake(t)
	text := strings.Repeat("aé漢🙂", 1000) // 10 bytes
	if err := f.ws.Desktop.Type(t.Context(), text); err != nil {
		t.Fatal(err)
	}
	var typed strings.Builder
	for _, request := range f.performed {
		size := 0
		for _, action := range request {
			part := action.GetTypeText().GetText()
			if len(part) == 0 || len(part) > 1024 || !utf8.ValidString(part) {
				t.Errorf("a part of %d bytes", len(part))
			}
			size += len(part)
			typed.WriteString(part)
		}
		if size > 4096 {
			t.Errorf("a request with %d bytes", size)
		}
	}
	if typed.String() != text || len(f.performed) != 3 {
		t.Errorf("typed %d bytes in %d requests", typed.Len(), len(f.performed))
	}

	f.performed = nil
	if err := f.ws.Desktop.Scroll(t.Context(), 1, 2, ScrollDown, 2000); err != nil {
		t.Fatal(err)
	}
	steps := 0
	for _, request := range f.performed {
		if len(request) > 64 {
			t.Errorf("a request with %d actions", len(request))
		}
		for _, action := range request {
			if n := int(action.GetScrollPointer().Amount); n < 1 || n > 16 {
				t.Errorf("an action with %d steps", n)
			} else {
				steps += n
			}
		}
	}
	if steps != 2000 || len(f.performed) != 2 {
		t.Errorf("%d steps in %d requests", steps, len(f.performed))
	}

	pause, err := Pause{4*time.Second + time.Microsecond}.steps()
	if err != nil || len(pause) != 3 || pause[0].GetWait().DurationMs != 2000 || pause[2].GetWait().DurationMs != 1 {
		t.Errorf("Pause: %v, %v", pause, err)
	}
	if err := f.ws.Desktop.Type(t.Context(), ""); err != nil {
		t.Errorf("typing nothing: %v", err)
	}
}

func TestDesktopPerform(t *testing.T) {
	f := newFake(t)
	for _, action := range []DesktopAction{
		nil, MouseMove{Point{-1, 0}}, MouseClick{Button: "side"}, MouseClick{Count: -1}, MouseClick{Count: 4}, MouseScroll{}, Pause{-time.Second},
		MouseScroll{Direction: ScrollUp, Amount: 1025}, Pause{10*time.Second + 1}, KeyPress{}, KeyPress{make([]string, 9)},
		TypeText{}, TypeText{"\xff"}, TypeText{strings.Repeat("x", 4097)}, WriteClipboard{}, WriteClipboard{strings.Repeat("x", 65537)}, WriteClipboard{"\xff"},
	} {
		if _, err := f.ws.Desktop.Perform(t.Context(), action); err == nil {
			t.Errorf("%#v was accepted", action)
		}
	}
	for limit, actions := range map[string][]DesktopAction{
		"64":   slices.Repeat([]DesktopAction{MouseMove{}}, 65),
		"4096": {TypeText{strings.Repeat("x", 4096)}, TypeText{"x"}},
		"10s":  {Pause{9 * time.Second}, Pause{1500 * time.Millisecond}},
		"no":   {},
	} {
		if _, err := f.ws.Desktop.Perform(t.Context(), actions...); err == nil || !strings.Contains(err.Error(), limit) {
			t.Errorf("Perform = %v, want the limit %s", err, limit)
		}
	}
	if err := f.ws.Desktop.Scroll(t.Context(), 1, 1, ScrollDown, 0); err == nil {
		t.Error("Scroll by nothing was accepted")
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

// Typing takes time, and the limit of the request leaves it. The fake sees the
// limit as the server does.
func TestDesktopTimeLimit(t *testing.T) {
	const ascii, mixed = 4096, "a漢"
	short, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	long, cancel := context.WithTimeout(t.Context(), time.Hour)
	defer cancel()
	for name, tt := range map[string]struct {
		ctx     context.Context
		actions []DesktopAction
		want    time.Duration
	}{
		"a click":              {t.Context(), []DesktopAction{MouseClick{}}, 30 * time.Second},
		"4096 characters":      {t.Context(), []DesktopAction{TypeText{strings.Repeat("x", ascii)}}, 30*time.Second + ascii*30*time.Millisecond},
		"several texts":        {t.Context(), []DesktopAction{TypeText{"ab"}, Pause{3 * time.Second}, TypeText{"cd"}}, 33*time.Second + 120*time.Millisecond},
		"other characters":     {t.Context(), []DesktopAction{TypeText{strings.Repeat(mixed, 100)}}, 30*time.Second + 200*30*time.Millisecond + 100*500*time.Millisecond},
		"an earlier deadline":  {short, []DesktopAction{TypeText{strings.Repeat("x", ascii)}}, 20 * time.Second},
		"a later deadline":     {long, []DesktopAction{TypeText{"x"}}, time.Hour},
		"a click with an hour": {long, []DesktopAction{MouseClick{}}, 30 * time.Second},
	} {
		f := newFake(t)
		if _, err := f.ws.Desktop.Perform(tt.ctx, tt.actions...); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := f.limits[0]; got > tt.want || got < tt.want-10*time.Second {
			t.Errorf("%s had %v, want %v", name, got, tt.want)
		}
	}

	// Every request of a long text has its own limit.
	f := newFake(t)
	if err := f.ws.Desktop.Type(t.Context(), strings.Repeat("x", 2*ascii)); err != nil {
		t.Fatal(err)
	}
	if len(f.limits) != 2 || min(f.limits[0], f.limits[1]) < 150*time.Second {
		t.Errorf("limits %v", f.limits)
	}

	// Without a limit of the client there is none.
	f = newFake(t, WithTimeout(0))
	if err := f.ws.Desktop.Type(t.Context(), "x"); err != nil || f.limits[0] != -1 {
		t.Errorf("limits %v, %v", f.limits, err)
	}
}
