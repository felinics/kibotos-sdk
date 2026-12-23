package kibotos

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	connect "connectrpc.com/connect/v2"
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
	// The workspace gives up after 30 seconds, so a request types for 20.
	for text, requests := range map[string]int{
		strings.Repeat("x", 666):     1,
		strings.Repeat("x", 667):     2,
		strings.Repeat("x", 4096):    7,
		strings.Repeat("aé漢🙂", 1000): 7,
		strings.Repeat("🙂", 1332):    2,
	} {
		f.performed = nil
		if err := f.ws.Desktop.Type(t.Context(), text); err != nil {
			t.Fatal(err)
		}
		var typed strings.Builder
		for _, request := range f.performed {
			bytes, characters := 0, 0
			for _, action := range request {
				part := action.GetTypeText().GetText()
				if len(part) == 0 || len(part) > 1024 || !utf8.ValidString(part) {
					t.Errorf("a part of %d bytes", len(part))
				}
				bytes, characters = bytes+len(part), characters+utf8.RuneCountInString(part)
				typed.WriteString(part)
			}
			if bytes > 4096 || time.Duration(characters)*30*time.Millisecond > 20*time.Second {
				t.Errorf("a request with %d characters, %d bytes", characters, bytes)
			}
		}
		if typed.String() != text || len(f.performed) != requests {
			t.Errorf("typed %d of %d bytes in %d requests, want %d", typed.Len(), len(text), len(f.performed), requests)
		}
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
		TypeText{}, TypeText{"\xff"}, TypeText{strings.Repeat("x", 667)}, WriteClipboard{}, WriteClipboard{strings.Repeat("x", 65537)}, WriteClipboard{"\xff"},
	} {
		if _, err := f.ws.Desktop.Perform(t.Context(), action); err == nil {
			t.Errorf("%#v was accepted", action)
		}
	}
	for limit, actions := range map[string][]DesktopAction{
		"64":           slices.Repeat([]DesktopAction{MouseMove{}}, 65),
		"20s":          {TypeText{strings.Repeat("x", 600)}, Pause{2 * time.Second}, TypeText{"x"}},
		"10s":          {Pause{9 * time.Second}, Pause{1500 * time.Millisecond}},
		"Desktop.Type": {TypeText{strings.Repeat("x", 667)}},
		"no":           {},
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
	shot, err := f.ws.Desktop.Screenshot(t.Context())
	if err != nil || shot.Format != "png" || shot.Width != 1280 || shot.Height != 800 || string(shot.Image) != "png" {
		t.Errorf("Screenshot = %+v, %v", shot, err)
	}
}

// Nobody knows how much of a failed request was typed, so it is sent once.
func TestDesktopInputIsSentOnce(t *testing.T) {
	for name, err := range map[string]error{
		"the platform gave up": failure(connect.CodeUnavailable, 0, true),
		"too many requests":    failure(connect.CodeResourceExhausted, 0, true),
		"not authorized yet": failureWith(connect.CodeUnavailable, &ctrlv1.ErrorDetail{
			Retryable: true, Stage: ctrlv1.FailureStage_FAILURE_STAGE_AUTHORIZING_DATA_PLANE}),
		"a revoked session": failure(connect.CodePermissionDenied, ctrlv1.FailureReason_FAILURE_REASON_SESSION_REVOKED, false),
	} {
		f := newFake(t)
		f.onControl = func(string) error { return err }
		if err := f.ws.Desktop.Type(t.Context(), strings.Repeat("x", 2000)); err == nil || f.called("PerformActions") != 1 {
			t.Errorf("%s: Type = %v after %d requests", name, err, f.called("PerformActions"))
		}
	}

	f := newFake(t)
	if err := f.ws.Desktop.Type(t.Context(), "break"); !IsConnectionError(err) || f.called("PerformActions") != 1 {
		t.Errorf("a broken connection: Type = %v after %d requests", err, f.called("PerformActions"))
	}

	// A request without a valid session is refused before anything is typed.
	f = newFake(t)
	for range 2 {
		if err := f.ws.Desktop.Type(t.Context(), "x"); err != nil {
			t.Error(err)
		}
		f.revoke()
	}
	if len(f.performed) != 2 || f.issuedSessions() != 2 {
		t.Errorf("typed %d times with %d sessions", len(f.performed), f.issuedSessions())
	}
	f.reject = true
	if err := f.ws.Desktop.Type(t.Context(), "x"); err == nil || f.issuedSessions() != 3 {
		t.Errorf("Type = %v with %d sessions", err, f.issuedSessions())
	}
}

// Typing takes time, and the limit of the request leaves it. The fake sees the
// limit as the server does.
func TestDesktopTimeLimit(t *testing.T) {
	const most = 666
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
		"the longest text":     {t.Context(), []DesktopAction{TypeText{strings.Repeat("x", most)}}, 30*time.Second + most*30*time.Millisecond},
		"several texts":        {t.Context(), []DesktopAction{TypeText{"ab"}, Pause{3 * time.Second}, TypeText{"cd"}}, 33*time.Second + 120*time.Millisecond},
		"other characters":     {t.Context(), []DesktopAction{TypeText{strings.Repeat("a漢", 100)}}, 36 * time.Second},
		"an earlier deadline":  {short, []DesktopAction{TypeText{strings.Repeat("x", most)}}, 20 * time.Second},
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
	if err := f.ws.Desktop.Type(t.Context(), strings.Repeat("x", 2*most)); err != nil {
		t.Fatal(err)
	}
	if len(f.limits) != 2 || min(f.limits[0], f.limits[1]) < 45*time.Second {
		t.Errorf("limits %v", f.limits)
	}

	// Without a limit of the client there is none.
	f = newFake(t, WithTimeout(0))
	if err := f.ws.Desktop.Type(t.Context(), "x"); err != nil || f.limits[0] != -1 {
		t.Errorf("limits %v, %v", f.limits, err)
	}
}
