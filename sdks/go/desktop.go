package kibotos

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/rpc/kibotos/ctrl/v1"
)

// Desktop controls the graphical desktop of a workspace. It needs a Pack that
// provides one. Positions are pixels from the upper left corner.
type Desktop struct{ ws *Workspace }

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
	proto() (*ctrlv1.DesktopAction, time.Duration, error)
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
		// Count is the number of clicks, by default one.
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
	// KeyPress presses keys together, such as "ctrl" and "c".
	KeyPress struct {
		// Keys are the names of the keys.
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
		// Text is the text.
		Text string
	}
	// Pause waits before the next step.
	Pause struct {
		// Duration is how long.
		Duration time.Duration
	}
)

// proto translates an action and tells how long it takes by itself.
func (a MouseMove) proto() (*ctrlv1.DesktopAction, time.Duration, error) {
	position, err := screenPosition(&a.To)
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_MovePointer{MovePointer: &ctrlv1.MovePointer{Position: position}}}, 0, err
}

func (a MouseClick) proto() (*ctrlv1.DesktopAction, time.Duration, error) {
	position, err1 := screenPosition(a.At)
	button, err2 := pointerButton(a.Button)
	count, err3 := amount(a.Count)
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_ClickPointer{
		ClickPointer: &ctrlv1.ClickPointer{Button: button, Count: count, Position: position},
	}}, 0, errors.Join(err1, err2, err3)
}

func (a MouseDown) proto() (*ctrlv1.DesktopAction, time.Duration, error) {
	position, err1 := screenPosition(a.At)
	button, err2 := pointerButton(a.Button)
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_PressPointer{
		PressPointer: &ctrlv1.PressPointer{Button: button, Position: position},
	}}, 0, errors.Join(err1, err2)
}

func (a MouseUp) proto() (*ctrlv1.DesktopAction, time.Duration, error) {
	position, err1 := screenPosition(a.At)
	button, err2 := pointerButton(a.Button)
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_ReleasePointer{
		ReleasePointer: &ctrlv1.ReleasePointer{Button: button, Position: position},
	}}, 0, errors.Join(err1, err2)
}

func (a MouseScroll) proto() (*ctrlv1.DesktopAction, time.Duration, error) {
	position, err1 := screenPosition(a.At)
	steps, err2 := amount(a.Amount)
	direction, ok := scrollDirections[a.Direction]
	if !ok {
		return nil, 0, fmt.Errorf("unknown scroll direction %q", a.Direction)
	}
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_ScrollPointer{
		ScrollPointer: &ctrlv1.ScrollPointer{Direction: direction, Amount: steps, Position: position},
	}}, 0, errors.Join(err1, err2)
}

func (a KeyPress) proto() (*ctrlv1.DesktopAction, time.Duration, error) {
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_PressKeys{PressKeys: &ctrlv1.PressKeys{Keys: a.Keys}}}, 0, nil
}

func (a TypeText) proto() (*ctrlv1.DesktopAction, time.Duration, error) {
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_TypeText{TypeText: &ctrlv1.TypeText{Text: a.Text}}}, 0, nil
}

func (a WriteClipboard) proto() (*ctrlv1.DesktopAction, time.Duration, error) {
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_WriteClipboard{WriteClipboard: &ctrlv1.WriteClipboard{Text: a.Text}}}, 0, nil
}

func (a Pause) proto() (*ctrlv1.DesktopAction, time.Duration, error) {
	ms := math.Ceil(float64(a.Duration) / float64(time.Millisecond))
	if ms < 0 || ms > math.MaxUint32 {
		return nil, 0, fmt.Errorf("a pause of %v is not possible", a.Duration)
	}
	return &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_Wait{Wait: &ctrlv1.WaitInput{DurationMs: uint32(ms)}}}, a.Duration, nil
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

// amount is a number of clicks or steps, by default one.
func amount(n int) (uint32, error) {
	if n < 0 || int64(n) > math.MaxUint32 {
		return 0, fmt.Errorf("%d times is not possible", n)
	}
	return uint32(max(n, 1)), nil
}

// Screenshot takes a picture of the screen.
func (d *Desktop) Screenshot(ctx context.Context) (*Screenshot, error) {
	var response *ctrlv1.ScreenshotResponse
	err := d.ws.call(ctx, true, func(ctx context.Context, s *session) (err error) {
		response, err = s.desktop.Screenshot(ctx, &ctrlv1.ScreenshotRequest{})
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
func (d *Desktop) Perform(ctx context.Context, actions ...DesktopAction) (Point, error) {
	request := &ctrlv1.PerformActionsRequest{}
	var takes time.Duration
	for i, action := range actions {
		if action == nil {
			return Point{}, fmt.Errorf("kibotos: action %d is nil", i+1)
		}
		out, duration, err := action.proto()
		if err != nil {
			return Point{}, fmt.Errorf("kibotos: action %d: %w", i+1, err)
		}
		request.Actions = append(request.Actions, out)
		takes += duration
	}
	var response *ctrlv1.PerformActionsResponse
	err := d.ws.callFor(ctx, takes, false, func(ctx context.Context, s *session) (err error) {
		response, err = s.desktop.PerformActions(ctx, request)
		return err
	})
	if err != nil {
		return Point{}, err
	}
	return Point{X: int(response.GetPointer().GetX()), Y: int(response.GetPointer().GetY())}, nil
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

// Scroll turns the wheel by a number of steps.
func (d *Desktop) Scroll(ctx context.Context, x, y int, direction ScrollDirection, amount int) error {
	return d.perform(ctx, MouseScroll{At: &Point{x, y}, Direction: direction, Amount: amount})
}

// Type types a text.
func (d *Desktop) Type(ctx context.Context, text string) error {
	return d.perform(ctx, TypeText{text})
}

// Press presses keys together, such as Press(ctx, "ctrl", "c").
func (d *Desktop) Press(ctx context.Context, keys ...string) error {
	return d.perform(ctx, KeyPress{keys})
}

// WriteClipboard puts a text on the clipboard.
func (d *Desktop) WriteClipboard(ctx context.Context, text string) error {
	return d.perform(ctx, WriteClipboard{text})
}
