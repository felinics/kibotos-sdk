package kibotos

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/rpc/kibotos/ctrl/v1"
)

// What a workspace accepts in one request.
const (
	maxActions   = 64
	maxKeys      = 8
	maxText      = 1024 // bytes of one action
	maxClipboard = 64 << 10
	maxClicks    = 3
	maxScroll    = 16
	maxPause     = 2 * time.Second
	maxPauses    = 10 * time.Second
	maxTime      = 20 * time.Second // of typing and pauses; it gives up after 30
)

// typingPerCharacter is how long typing one character may take. A workspace
// types them one after the other.
const typingPerCharacter = 30 * time.Millisecond

// maxCharacters is the longest text of one request.
const maxCharacters = int(maxTime / typingPerCharacter)

// Desktop controls the graphical desktop of a workspace. It needs a Pack that
// provides one. Positions are pixels from the upper left corner.
type Desktop struct{ session *Session }

// Point is a position on the screen.
type Point struct {
	// X is the distance from the left.
	X int
	// Y is the distance from the top.
	Y int
}

// Screenshot is a picture of the screen.
type Screenshot struct {
	// Image is the encoded picture.
	Image []byte
	// Format is the encoding, such as "png".
	Format string
	// Width is the width of the screen in pixels.
	Width int
	// Height is the height of the screen in pixels.
	Height int
}

// MouseButton is a button of the mouse.
type MouseButton string

// The buttons of the mouse.
const (
	MouseButtonLeft   MouseButton = "left"
	MouseButtonMiddle MouseButton = "middle"
	MouseButtonRight  MouseButton = "right"
)

// ScrollDirection is where to scroll to.
type ScrollDirection string

// Where to scroll to.
const (
	ScrollUp    ScrollDirection = "up"
	ScrollDown  ScrollDirection = "down"
	ScrollLeft  ScrollDirection = "left"
	ScrollRight ScrollDirection = "right"
)

// DesktopAction is a step of [Desktop.Perform]: [MouseMove], [MouseClick],
// [MouseDown], [MouseUp], [MouseScroll], [KeyPress], [TypeText],
// [WriteClipboard] or [Pause].
type DesktopAction interface {
	// steps translates the action. One that is larger than what a workspace
	// accepts becomes several, if that makes no difference.
	steps() ([]*ctrlv1.DesktopAction, error)
}

type (
	// MouseMove moves the pointer.
	MouseMove struct {
		// To is where to.
		To Point
	}
	// MouseClick clicks a button.
	MouseClick struct {
		// At is where to click; nil stands for where the pointer is.
		At *Point
		// Button is the button, by default the left one.
		Button MouseButton
		// Count is the number of clicks, at most three and by default one.
		Count int
	}
	// MouseDown presses a button and holds it until [MouseUp]. At the end of
	// [Desktop.Perform] every button is released.
	MouseDown struct {
		// At is where to press; nil stands for where the pointer is.
		At *Point
		// Button is the button, by default the left one.
		Button MouseButton
	}
	// MouseUp releases a button.
	MouseUp struct {
		// At is where to release; nil stands for where the pointer is.
		At *Point
		// Button is the button, by default the left one.
		Button MouseButton
	}
	// MouseScroll turns the wheel.
	MouseScroll struct {
		// At is where to scroll; nil stands for where the pointer is.
		At *Point
		// Direction is where to scroll to.
		Direction ScrollDirection
		// Amount is the number of steps, by default one.
		Amount int
	}
	// KeyPress presses keys together, such as "ctrl" and "c". See
	// [Desktop.Press] for the names.
	KeyPress struct {
		// Keys are the names of up to eight keys.
		Keys []string
	}
	// TypeText types a text. For a long one, [WriteClipboard] and a [KeyPress]
	// that pastes are faster.
	TypeText struct {
		// Text is the text.
		Text string
	}
	// WriteClipboard puts a text on the clipboard. Paste it in the same
	// [Desktop.Perform], because any application can replace it afterwards.
	WriteClipboard struct {
		// Text is the text, at most 64 KiB.
		Text string
	}
	// Pause waits before the next step.
	Pause struct {
		// Duration is how long.
		Duration time.Duration
	}
)

func (a MouseMove) steps() ([]*ctrlv1.DesktopAction, error) {
	position, err := screenPosition(&a.To)
	return []*ctrlv1.DesktopAction{{Action: &ctrlv1.DesktopAction_MovePointer{
		MovePointer: &ctrlv1.MovePointer{Position: position},
	}}}, err
}

func (a MouseClick) steps() ([]*ctrlv1.DesktopAction, error) {
	position, err1 := screenPosition(a.At)
	button, err2 := pointerButton(a.Button)
	if a.Count < 0 || a.Count > maxClicks {
		return nil, fmt.Errorf("%d clicks are not possible, the limit is %d", a.Count, maxClicks)
	}
	return []*ctrlv1.DesktopAction{{Action: &ctrlv1.DesktopAction_ClickPointer{
		ClickPointer: &ctrlv1.ClickPointer{Button: button, Count: uint32(max(a.Count, 1)), Position: position},
	}}}, errors.Join(err1, err2)
}

func (a MouseDown) steps() ([]*ctrlv1.DesktopAction, error) {
	position, err1 := screenPosition(a.At)
	button, err2 := pointerButton(a.Button)
	return []*ctrlv1.DesktopAction{{Action: &ctrlv1.DesktopAction_PressPointer{
		PressPointer: &ctrlv1.PressPointer{Button: button, Position: position},
	}}}, errors.Join(err1, err2)
}

func (a MouseUp) steps() ([]*ctrlv1.DesktopAction, error) {
	position, err1 := screenPosition(a.At)
	button, err2 := pointerButton(a.Button)
	return []*ctrlv1.DesktopAction{{Action: &ctrlv1.DesktopAction_ReleasePointer{
		ReleasePointer: &ctrlv1.ReleasePointer{Button: button, Position: position},
	}}}, errors.Join(err1, err2)
}

func (a MouseScroll) steps() ([]*ctrlv1.DesktopAction, error) {
	position, err := screenPosition(a.At)
	if err != nil {
		return nil, err
	}
	direction, ok := scrollDirections[a.Direction]
	if !ok {
		return nil, fmt.Errorf("unknown scroll direction %q", a.Direction)
	}
	if a.Amount < 0 || a.Amount > maxActions*maxScroll {
		return nil, fmt.Errorf("%d scroll steps are not possible in one request, the limit is %d", a.Amount, maxActions*maxScroll)
	}
	var out []*ctrlv1.DesktopAction
	for left := max(a.Amount, 1); left > 0; left -= maxScroll {
		out = append(out, &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_ScrollPointer{
			ScrollPointer: &ctrlv1.ScrollPointer{Direction: direction, Amount: uint32(min(left, maxScroll)), Position: position},
		}})
	}
	return out, nil
}

func (a KeyPress) steps() ([]*ctrlv1.DesktopAction, error) {
	if len(a.Keys) == 0 || len(a.Keys) > maxKeys {
		return nil, fmt.Errorf("%d keys cannot be pressed together, it takes 1 to %d", len(a.Keys), maxKeys)
	}
	return []*ctrlv1.DesktopAction{{Action: &ctrlv1.DesktopAction_PressKeys{PressKeys: &ctrlv1.PressKeys{Keys: a.Keys}}}}, nil
}

func (a TypeText) steps() ([]*ctrlv1.DesktopAction, error) {
	switch {
	case a.Text == "":
		return nil, errors.New("there is no text to type")
	case !utf8.ValidString(a.Text):
		return nil, errors.New("the text is not valid UTF-8")
	}
	if n := utf8.RuneCountInString(a.Text); n > maxCharacters {
		return nil, fmt.Errorf("typing %d characters takes too long for one request, the limit is %d; Desktop.Type sends several", n, maxCharacters)
	}
	var out []*ctrlv1.DesktopAction
	for rest := a.Text; rest != ""; {
		var part string
		part, rest = cutText(rest, maxText)
		out = append(out, &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_TypeText{TypeText: &ctrlv1.TypeText{Text: part}}})
	}
	return out, nil
}

// cutText cuts valid UTF-8 after at most limit bytes, between two characters.
func cutText(text string, limit int) (part, rest string) {
	if len(text) <= limit {
		return text, ""
	}
	for !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit], text[limit:]
}

func (a WriteClipboard) steps() ([]*ctrlv1.DesktopAction, error) {
	if a.Text == "" || len(a.Text) > maxClipboard {
		return nil, fmt.Errorf("a text of %d bytes cannot be put on the clipboard, it takes 1 to %d", len(a.Text), maxClipboard)
	}
	if !utf8.ValidString(a.Text) {
		return nil, errors.New("the text is not valid UTF-8")
	}
	return []*ctrlv1.DesktopAction{{Action: &ctrlv1.DesktopAction_WriteClipboard{WriteClipboard: &ctrlv1.WriteClipboard{Text: a.Text}}}}, nil
}

func (a Pause) steps() ([]*ctrlv1.DesktopAction, error) {
	if a.Duration < 0 || a.Duration > maxPauses {
		return nil, fmt.Errorf("a pause of %v is not possible in one request, the limit is %v", a.Duration, maxPauses)
	}
	var out []*ctrlv1.DesktopAction
	for left := a.Duration; left > 0; left -= maxPause {
		ms := (min(left, maxPause) + time.Millisecond - 1) / time.Millisecond
		out = append(out, &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_Wait{Wait: &ctrlv1.WaitInput{DurationMs: uint32(ms)}}})
	}
	return out, nil
}

var (
	pointerButtons = map[MouseButton]ctrlv1.PointerButton{
		"":                ctrlv1.PointerButton_POINTER_BUTTON_LEFT,
		MouseButtonLeft:   ctrlv1.PointerButton_POINTER_BUTTON_LEFT,
		MouseButtonMiddle: ctrlv1.PointerButton_POINTER_BUTTON_MIDDLE,
		MouseButtonRight:  ctrlv1.PointerButton_POINTER_BUTTON_RIGHT,
	}
	scrollDirections = map[ScrollDirection]ctrlv1.ScrollDirection{
		ScrollUp:    ctrlv1.ScrollDirection_SCROLL_DIRECTION_UP,
		ScrollDown:  ctrlv1.ScrollDirection_SCROLL_DIRECTION_DOWN,
		ScrollLeft:  ctrlv1.ScrollDirection_SCROLL_DIRECTION_LEFT,
		ScrollRight: ctrlv1.ScrollDirection_SCROLL_DIRECTION_RIGHT,
	}
)

func screenPosition(p *Point) (*ctrlv1.ScreenPosition, error) {
	if p == nil {
		return nil, nil
	}
	if p.X < 0 || p.Y < 0 || int64(p.X) > math.MaxUint32 || int64(p.Y) > math.MaxUint32 {
		return nil, fmt.Errorf("the position %d, %d is not on the screen", p.X, p.Y)
	}
	return &ctrlv1.ScreenPosition{X: uint32(p.X), Y: uint32(p.Y)}, nil
}

func pointerButton(b MouseButton) (ctrlv1.PointerButton, error) {
	button, ok := pointerButtons[b]
	if !ok {
		return 0, fmt.Errorf("unknown mouse button %q", b)
	}
	return button, nil
}

// Screenshot takes a picture of the screen.
func (d *Desktop) Screenshot(ctx context.Context) (*Screenshot, error) {
	var response *ctrlv1.ScreenshotResponse
	err := d.session.call(ctx, true, func(ctx context.Context, g *grant) (err error) {
		response, err = g.desktop.Screenshot(ctx, &ctrlv1.ScreenshotRequest{})
		return err
	})
	if err != nil {
		return nil, err
	}
	return &Screenshot{
		Image: response.Image, Width: int(response.Width), Height: int(response.Height),
		Format: strings.ToLower(strings.TrimPrefix(response.Format.String(), "SCREENSHOT_FORMAT_")),
	}, nil
}

// Perform carries out several steps in one request and returns where the
// pointer is afterwards. All steps are checked before the first one. A step
// that fails ends it; the steps before it have been carried out. Buttons and
// keys do not stay pressed after it.
//
// One request takes up to 64 actions, pauses of 10 seconds, and 20 seconds for
// typing and pauses together. A character counts as 30 milliseconds, so that a
// request types up to 666; [Desktop.Type] sends longer texts in several
// requests. Scrolling counts as one action for every 16 steps, a text for every
// 1024 bytes, and a pause for every 2 seconds.
//
// A request that fails is not repeated, because some of it may have been
// carried out. The time that typing and pauses take is added to the timeout of
// the client. If ctx has a deadline, only that limits such a request.
func (d *Desktop) Perform(ctx context.Context, actions ...DesktopAction) (Point, error) {
	request := &ctrlv1.PerformActionsRequest{}
	for i, action := range actions {
		if action == nil {
			return Point{}, fmt.Errorf("kibotos: action %d is nil", i+1)
		}
		steps, err := action.steps()
		if err != nil {
			return Point{}, fmt.Errorf("kibotos: action %d: %w", i+1, err)
		}
		request.Actions = append(request.Actions, steps...)
	}
	var typing, pauses time.Duration
	for _, step := range request.Actions {
		typing += time.Duration(utf8.RuneCountInString(step.GetTypeText().GetText())) * typingPerCharacter
		pauses += time.Duration(step.GetWait().GetDurationMs()) * time.Millisecond
	}
	switch n := len(request.Actions); {
	case n == 0:
		return Point{}, errors.New("kibotos: there is no action to perform")
	case n > maxActions:
		return Point{}, fmt.Errorf("kibotos: %d actions are too many for one request, the limit is %d", n, maxActions)
	case pauses > maxPauses:
		return Point{}, fmt.Errorf("kibotos: pauses of %v are too long for one request, the limit is %v", pauses, maxPauses)
	case typing+pauses > maxTime:
		return Point{}, fmt.Errorf("kibotos: typing and pauses of about %v are too long for one request, the limit is %v", typing+pauses, maxTime)
	}
	return d.send(ctx, typing+pauses, request)
}

// send sends input once: nothing may be typed or clicked twice. The exception
// is a session that has expired, because the workspace refuses it before it
// carries out anything. A revoked session is none, as it also ends requests
// that have begun.
func (d *Desktop) send(ctx context.Context, takes time.Duration, request *ctrlv1.PerformActionsRequest) (Point, error) {
	target := v1.ServiceTarget{}
	for first := true; ; first = false {
		g, err := d.session.grant(ctx, target, false)
		if err != nil {
			return Point{}, err
		}
		attempt, cancel := ctx, context.CancelFunc(func() {})
		// How long it takes is an estimate, so a later deadline of the caller
		// is better than that.
		if _, limited := ctx.Deadline(); d.session.client.timeout > 0 && (takes == 0 || !limited) {
			attempt, cancel = context.WithTimeout(ctx, d.session.client.timeout+takes)
		}
		response, err := g.desktop.PerformActions(attempt, request)
		cancel()
		if err == nil {
			return Point{X: int(response.GetPointer().GetX()), Y: int(response.GetPointer().GetY())}, nil
		}
		err = rpcError(ctx, err)
		if sessionRejected(err) {
			d.session.drop(target, g)
		}
		if !first || !matches(err, func(e *APIError) bool { return e.sessionCall && e.Status == http.StatusUnauthorized }) {
			return Point{}, err
		}
	}
}

func (d *Desktop) perform(ctx context.Context, actions ...DesktopAction) error {
	_, err := d.Perform(ctx, actions...)
	return err
}

// Move moves the pointer.
func (d *Desktop) Move(ctx context.Context, x, y int) error {
	return d.perform(ctx, MouseMove{Point{x, y}})
}

// Click clicks the left button.
func (d *Desktop) Click(ctx context.Context, x, y int) error {
	return d.perform(ctx, MouseClick{At: &Point{x, y}})
}

// DoubleClick clicks the left button twice.
func (d *Desktop) DoubleClick(ctx context.Context, x, y int) error {
	return d.perform(ctx, MouseClick{At: &Point{x, y}, Count: 2})
}

// RightClick clicks the right button.
func (d *Desktop) RightClick(ctx context.Context, x, y int) error {
	return d.perform(ctx, MouseClick{At: &Point{x, y}, Button: MouseButtonRight})
}

// Drag moves the pointer from one position to another with the left button
// pressed.
func (d *Desktop) Drag(ctx context.Context, from, to Point) error {
	return d.perform(ctx, MouseDown{At: &from}, MouseMove{to}, MouseUp{At: &to})
}

// Scroll turns the wheel by a number of steps. Many steps are sent in several
// requests.
func (d *Desktop) Scroll(ctx context.Context, x, y int, direction ScrollDirection, amount int) error {
	if amount < 1 {
		return errors.New("kibotos: the number of scroll steps must be positive")
	}
	for ; amount > 0; amount -= maxActions * maxScroll {
		if err := d.perform(ctx, MouseScroll{At: &Point{x, y}, Direction: direction, Amount: min(amount, maxActions*maxScroll)}); err != nil {
			return err
		}
	}
	return nil
}

// Type types a text, one character after the other. A long text takes time:
// about a minute for 4096 characters. Pasting it with [WriteClipboard] and a
// [KeyPress] is faster.
//
// A text of more than 666 characters is sent in several requests. When one of
// them fails, the beginning has been typed, and Type does not go on.
func (d *Desktop) Type(ctx context.Context, text string) error {
	if !utf8.ValidString(text) {
		return errors.New("kibotos: the text is not valid UTF-8")
	}
	for text != "" {
		end, characters := len(text), 0
		for i := range text {
			if characters++; characters > maxCharacters {
				end = i
				break
			}
		}
		if err := d.perform(ctx, TypeText{text[:end]}); err != nil {
			return err
		}
		text = text[end:]
	}
	return nil
}

// Press presses up to eight keys together, such as Press(ctx, "ctrl", "c").
// They are pressed in this order and released in the reverse order.
//
// A key is a single character or one of these names, in upper or lower case:
// shift, ctrl, alt, super, enter, tab, escape, backspace, delete, insert,
// space, home, end, pageup, pagedown, up, down, left, right, and f1 to f12.
func (d *Desktop) Press(ctx context.Context, keys ...string) error {
	return d.perform(ctx, KeyPress{keys})
}

// WriteClipboard puts a text of at most 64 KiB on the clipboard. Any
// application can replace it afterwards; to paste it for certain, do both in
// one [Desktop.Perform].
func (d *Desktop) WriteClipboard(ctx context.Context, text string) error {
	return d.perform(ctx, WriteClipboard{text})
}
