package guest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protojson"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
)

// The size of the screen.
const (
	ScreenWidth  = 1280
	ScreenHeight = 800
)

// The limits of one PerformActions.
const (
	maxActions     = 64
	maxClicks      = 3
	maxScroll      = 16
	maxChord       = 8
	maxTextBytes   = 1024
	maxAllText     = 4096
	maxClipboard   = 64 << 10
	maxWaitMillis  = 2000
	maxTotalMillis = 10000
)

// keyNames are the keys that are not a character. Upper and lower case do not
// matter.
var keyNames = func() map[string]bool {
	names := map[string]bool{}
	for _, name := range strings.Fields("shift ctrl alt super enter tab escape backspace delete insert space home end pageup pagedown up down left right f1 f2 f3 f4 f5 f6 f7 f8 f9 f10 f11 f12") {
		names[name] = true
	}
	return names
}()

// Desktop records what is done to it instead of doing anything.
type Desktop struct {
	mu      sync.Mutex
	pointer image.Point
	actions []Action
}

// Action is one action a client performed.
type Action struct {
	Time time.Time `json:"time"`
	// Action is the DesktopAction in the JSON form of the contract.
	Action json.RawMessage `json:"action"`
}

// Actions returns what was performed, oldest first.
func (d *Desktop) Actions() []Action {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]Action{}, d.actions...)
}

// Screenshot draws the screen: a plain area with a cross at the pointer.
func (d *Desktop) Screenshot() ([]byte, error) {
	d.mu.Lock()
	at := d.pointer
	d.mu.Unlock()
	screen := image.NewPaletted(image.Rect(0, 0, ScreenWidth, ScreenHeight), color.Palette{color.RGBA{38, 50, 56, 255}, color.White})
	pointer := image.NewUniform(color.White)
	draw.Draw(screen, image.Rect(at.X-8, at.Y, at.X+9, at.Y+1), pointer, image.Point{}, draw.Src)
	draw.Draw(screen, image.Rect(at.X, at.Y-8, at.X+1, at.Y+9), pointer, image.Point{}, draw.Src)
	var out bytes.Buffer
	err := png.Encode(&out, screen)
	return out.Bytes(), err
}

// Perform checks all actions and then records them. The time of the waits is
// not spent.
func (d *Desktop) Perform(actions []*ctrlv1.DesktopAction) (*ctrlv1.ScreenPosition, error) {
	if len(actions) < 1 || len(actions) > maxActions {
		return nil, beyond("the request has %d actions, but must have 1 to %d", len(actions), maxActions)
	}
	text, waited := 0, 0
	for i, action := range actions {
		if problem := check(action, &text, &waited); problem != nil {
			problem.Message = fmt.Sprintf("action %d: %s", i+1, problem.Message)
			return nil, problem
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, action := range actions {
		if at := position(action); at != nil {
			d.pointer = image.Pt(int(at.GetX()), int(at.GetY()))
		}
		data, err := protojson.Marshal(action)
		if err != nil {
			return nil, err
		}
		d.actions = append(d.actions, Action{Time: time.Now(), Action: data})
	}
	return &ctrlv1.ScreenPosition{X: uint32(d.pointer.X), Y: uint32(d.pointer.Y)}, nil
}

// position is where an action moves the pointer, or nil.
func position(action *ctrlv1.DesktopAction) *ctrlv1.ScreenPosition {
	switch action := action.GetAction().(type) {
	case *ctrlv1.DesktopAction_MovePointer:
		return action.MovePointer.GetPosition()
	case *ctrlv1.DesktopAction_ClickPointer:
		return action.ClickPointer.GetPosition()
	case *ctrlv1.DesktopAction_PressPointer:
		return action.PressPointer.GetPosition()
	case *ctrlv1.DesktopAction_ReleasePointer:
		return action.ReleasePointer.GetPosition()
	case *ctrlv1.DesktopAction_ScrollPointer:
		return action.ScrollPointer.GetPosition()
	}
	return nil
}

// check returns what is wrong with an action, or nil. It adds up the text and
// the waits of the request.
func check(action *ctrlv1.DesktopAction, text, waited *int) *Failure {
	if at := position(action); at != nil && (at.GetX() >= ScreenWidth || at.GetY() >= ScreenHeight) {
		return invalid("the position is outside the screen")
	}
	button := func(button ctrlv1.PointerButton) *Failure {
		if button < ctrlv1.PointerButton_POINTER_BUTTON_LEFT || button > ctrlv1.PointerButton_POINTER_BUTTON_RIGHT {
			return invalid("the button is not known")
		}
		return nil
	}
	switch action := action.GetAction().(type) {
	case *ctrlv1.DesktopAction_MovePointer:
		if action.MovePointer.GetPosition() == nil {
			return invalid("a move needs a position")
		}
	case *ctrlv1.DesktopAction_ClickPointer:
		if count := action.ClickPointer.GetCount(); count < 1 || count > maxClicks {
			return beyond("count is %d, but must be 1 to %d", count, maxClicks)
		}
		return button(action.ClickPointer.GetButton())
	case *ctrlv1.DesktopAction_PressPointer:
		return button(action.PressPointer.GetButton())
	case *ctrlv1.DesktopAction_ReleasePointer:
		return button(action.ReleasePointer.GetButton())
	case *ctrlv1.DesktopAction_ScrollPointer:
		scroll := action.ScrollPointer
		if amount := scroll.GetAmount(); amount < 1 || amount > maxScroll {
			return beyond("amount is %d, but must be 1 to %d", amount, maxScroll)
		}
		if scroll.GetDirection() < ctrlv1.ScrollDirection_SCROLL_DIRECTION_UP || scroll.GetDirection() > ctrlv1.ScrollDirection_SCROLL_DIRECTION_RIGHT {
			return invalid("the direction is not known")
		}
	case *ctrlv1.DesktopAction_PressKeys:
		keys := action.PressKeys.GetKeys()
		if len(keys) < 1 || len(keys) > maxChord {
			return beyond("the chord has %d keys, but must have 1 to %d", len(keys), maxChord)
		}
		for _, key := range keys {
			if utf8.RuneCountInString(key) != 1 && !keyNames[strings.ToLower(key)] {
				return invalid(fmt.Sprintf("%q is not a key name", key))
			}
		}
	case *ctrlv1.DesktopAction_TypeText:
		size := len(action.TypeText.GetText())
		if size < 1 || size > maxTextBytes {
			return beyond("the text to type has %d bytes, but must have 1 to %d", size, maxTextBytes)
		}
		if *text += size; *text > maxAllText {
			return beyond("all texts to type have more than %d bytes together", maxAllText)
		}
	case *ctrlv1.DesktopAction_WriteClipboard:
		if size := len(action.WriteClipboard.GetText()); size < 1 || size > maxClipboard {
			return beyond("the clipboard text has %d bytes, but must have 1 to %d", size, maxClipboard)
		}
	case *ctrlv1.DesktopAction_Wait:
		millis := int(action.Wait.GetDurationMs())
		if millis < 1 || millis > maxWaitMillis {
			return beyond("the wait takes %d ms, but must take 1 to %d", millis, maxWaitMillis)
		}
		if *waited += millis; *waited > maxTotalMillis {
			return beyond("all waits take more than %d ms together", maxTotalMillis)
		}
	default:
		return invalid("the action is empty or not known")
	}
	return nil
}
