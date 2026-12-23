package harness

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
)

func moveTo(x, y uint32) *ctrlv1.DesktopAction {
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_MovePointer{MovePointer: &ctrlv1.MovePointer{Position: &ctrlv1.ScreenPosition{X: x, Y: y}}}}
}

func click(count uint32) *ctrlv1.DesktopAction {
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_ClickPointer{ClickPointer: &ctrlv1.ClickPointer{Button: ctrlv1.PointerButton_POINTER_BUTTON_LEFT, Count: count}}}
}

func scroll(amount uint32) *ctrlv1.DesktopAction {
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_ScrollPointer{ScrollPointer: &ctrlv1.ScrollPointer{Direction: ctrlv1.ScrollDirection_SCROLL_DIRECTION_UP, Amount: amount}}}
}

func press(keys ...string) *ctrlv1.DesktopAction {
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_PressKeys{PressKeys: &ctrlv1.PressKeys{Keys: keys}}}
}

func typing(text string) *ctrlv1.DesktopAction {
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_TypeText{TypeText: &ctrlv1.TypeText{Text: text}}}
}

func clipboard(text string) *ctrlv1.DesktopAction {
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_WriteClipboard{WriteClipboard: &ctrlv1.WriteClipboard{Text: text}}}
}

func wait(millis uint32) *ctrlv1.DesktopAction {
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_Wait{Wait: &ctrlv1.WaitInput{DurationMs: millis}}}
}

func times(count int, action *ctrlv1.DesktopAction) []*ctrlv1.DesktopAction {
	actions := make([]*ctrlv1.DesktopAction, count)
	for i := range actions {
		actions[i] = action
	}
	return actions
}

func TestDesktop(t *testing.T) {
	c := start(t)
	w := c.workspace(object{})
	rpc := connectTo(c.session(w.ID))
	ctx := context10(t)
	got, err := rpc.PerformActions(ctx, &ctrlv1.PerformActionsRequest{Actions: []*ctrlv1.DesktopAction{moveTo(10, 20), typing("héllo"), press("Ctrl", "SHIFT", "a"), press("PageUp"), press("é")}})
	if err != nil || got.GetPointer().GetX() != 10 || got.GetPointer().GetY() != 20 {
		t.Errorf("pointer %v, %v", got, err)
	}
	// Nothing is performed when one of the actions is not valid.
	for _, bad := range []*ctrlv1.DesktopAction{press("Control"), moveTo(5000, 0), {}} {
		_, err = rpc.PerformActions(ctx, &ctrlv1.PerformActionsRequest{Actions: []*ctrlv1.DesktopAction{moveTo(1, 1), bad}})
		wantFailure(t, err, "invalid_argument", "FAILURE_REASON_INVALID_REQUEST")
	}
	var actions []struct{ Action object }
	if err := json.Unmarshal(c.steer("GET", "/workspaces/"+w.ID+"/desktop/actions", nil), &actions); err != nil || len(actions) != 5 || actions[1].Action["typeText"] == nil {
		t.Errorf("actions %v, %v", actions, err)
	}
	shot, err := rpc.Screenshot(ctx, &ctrlv1.ScreenshotRequest{})
	if err != nil || !strings.HasPrefix(string(shot.GetImage()), "\x89PNG") {
		t.Errorf("screenshot %v", err)
	}
}

// TestPlatformLimits checks each limit of the platform from both sides. A
// request beyond one is refused and recorded.
func TestPlatformLimits(t *testing.T) {
	c := start(t)
	session := c.session(c.workspace(object{}).ID)
	rpc := connectTo(session)
	ctx := context10(t)
	started, err := rpc.Start(ctx, pipe(true, "sleep", "60"))
	if err != nil {
		t.Fatal(err)
	}
	attached, err := read(started.Receive, func(got *output) bool { return got.attached != nil })
	if err != nil {
		t.Fatal(err)
	}
	perform := func(actions ...*ctrlv1.DesktopAction) func() error {
		return func() error {
			_, err := rpc.PerformActions(ctx, &ctrlv1.PerformActionsRequest{Actions: actions})
			return err
		}
	}
	input := func(size int) func() error {
		return func() error {
			_, err := rpc.SendInput(ctx, &ctrlv1.SendInputRequest{ExecId: attached.attached.GetExecId(), Data: make([]byte, size)})
			return err
		}
	}
	list := func(depth uint32) func() error {
		return func() error {
			_, err := rpc.ListDir(ctx, &ctrlv1.ListDirRequest{Path: "/workspace", Depth: depth})
			return err
		}
	}
	keys := strings.Split("abcdefghi", "")
	for name, call := range map[string]func() error{
		"actions": perform(times(64, moveTo(1, 1))...), "keys": perform(press(keys[:8]...)),
		"text": perform(times(4, typing(strings.Repeat("a", 1024)))...), "clipboard": perform(clipboard(strings.Repeat("a", 65536))),
		"clicks": perform(click(1), click(3)), "scroll": perform(scroll(1), scroll(16)), "waits": perform(times(5, wait(2000))...),
		"input": input(65536), "depth 1": list(1), "depth 64": list(64),
	} {
		if err := call(); err != nil {
			t.Errorf("%s within the limit: %v", name, err)
		}
	}
	if violations := c.report().Violations; len(violations) != 0 {
		t.Fatalf("violations within the limits: %+v", violations)
	}
	for _, test := range []struct {
		call    func() error
		message string
	}{
		{perform(), "the request has 0 actions, but must have 1 to 64"},
		{perform(times(65, moveTo(1, 1))...), "the request has 65 actions"},
		{perform(press()), "action 1: the chord has 0 keys, but must have 1 to 8"},
		{perform(press(keys...)), "action 1: the chord has 9 keys"},
		{perform(typing("")), "action 1: the text to type has 0 bytes, but must have 1 to 1024"},
		{perform(moveTo(1, 1), typing(strings.Repeat("é", 513))), "action 2: the text to type has 1026 bytes"},
		{perform(append(times(4, typing(strings.Repeat("a", 1024))), typing("a"))...), "action 5: all texts to type have more than 4096 bytes together"},
		{perform(clipboard(strings.Repeat("a", 65537))), "action 1: the clipboard text has 65537 bytes"},
		{perform(click(0)), "action 1: count is 0, but must be 1 to 3"},
		{perform(click(4)), "action 1: count is 4"},
		{perform(scroll(0)), "action 1: amount is 0, but must be 1 to 16"},
		{perform(scroll(17)), "action 1: amount is 17"},
		{perform(wait(2001)), "action 1: the wait takes 2001 ms, but must take 1 to 2000"},
		{perform(append(times(5, wait(2000)), wait(1))...), "action 6: all waits take more than 10000 ms together"},
		{input(65537), "data has 65537 bytes, but one SendInput carries at most 65536"},
		{list(0), "depth is 0, but must be 1 to 64"},
		{list(65), "depth is 65"},
	} {
		wantFailure(t, test.call(), "invalid_argument", "FAILURE_REASON_INVALID_REQUEST")
		if count := c.violations("limit of the platform: " + test.message); count != 1 {
			t.Errorf("%d violations with %q: %+v", count, test.message, c.report().Violations)
		}
	}
	// Text that is not UTF-8 does not get through the message format.
	header := http.Header{"Content-Type": {"application/proto"}, "Connect-Protocol-Version": {"1"}}
	c.send(http.StatusBadRequest, "POST", session.Endpoint+"/kibotos.ctrl.v1.DesktopService/PerformActions", session.Credential, header, strings.NewReader("\x0a\x05\x3a\x03\x0a\x01\xff"))
	if c.violations("UTF-8") != 1 {
		t.Errorf("violations %+v", c.report().Violations)
	}
}
