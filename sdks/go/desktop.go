package kibotos

import (
	"context"
	"time"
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
type DesktopAction interface{ desktopAction() }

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
	// MouseDown presses a button and holds it.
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
	// TypeText types a text.
	TypeText struct {
		// Text is the text.
		Text string
	}
	// WriteClipboard puts a text on the clipboard.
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

func (MouseMove) desktopAction()      {}
func (MouseClick) desktopAction()     {}
func (MouseDown) desktopAction()      {}
func (MouseUp) desktopAction()        {}
func (MouseScroll) desktopAction()    {}
func (KeyPress) desktopAction()       {}
func (TypeText) desktopAction()       {}
func (WriteClipboard) desktopAction() {}
func (Pause) desktopAction()          {}

// Screenshot takes a picture of the screen.
func (d *Desktop) Screenshot(ctx context.Context) (*Screenshot, error) { panic(todo) }

// Perform carries out several steps in one request and returns where the
// pointer is afterwards. A step that fails ends it; the steps before it have
// been carried out.
func (d *Desktop) Perform(ctx context.Context, actions ...DesktopAction) (Point, error) { panic(todo) }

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
