package prompt

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"golang.org/x/term"
)

func TestPrompterSelectInputAndConfirm(t *testing.T) {
	t.Parallel()

	opts := []Option{
		{Value: "python-3.12", Label: "python-3.12", Description: "Python 3.12"},
		{Value: "node-22", Label: "node-22", Description: "Node 22"},
	}

	// Non-TTY fallback: empty enters default, substring matches uniquely, invalid retries cleanly.
	in := strings.NewReader("\nnode\n99\n2\n")
	var out bytes.Buffer
	p := New(in, &out, false)

	got, err := p.Select("Pick:", "Template", opts, 0)
	if err != nil || got.Value != "python-3.12" {
		t.Fatalf("default select = (%+v, %v), want python-3.12", got, err)
	}
	got, err = p.Select("Pick:", "Template", opts, 0)
	if err != nil || got.Value != "node-22" {
		t.Fatalf("substring select = (%+v, %v), want node-22", got, err)
	}
	got, err = p.Select("Pick:", "Template", opts, 0)
	if err != nil || got.Value != "node-22" {
		t.Fatalf("retry select = (%+v, %v), want node-22", got, err)
	}

	// Confirm and EOF cancellation.
	p2 := New(strings.NewReader("yes\n\n"), &out, false)
	if ok, err := p2.Confirm("Sure?", false); err != nil || !ok {
		t.Fatalf("Confirm yes = (%v, %v)", ok, err)
	}
	if ok, err := p2.Confirm("Sure?", false); err != nil || ok {
		t.Fatalf("Confirm default false = (%v, %v)", ok, err)
	}
	if _, err := p2.Confirm("Sure?", false); !errors.Is(err, ErrCancelled) {
		t.Fatalf("Confirm EOF err = %v, want ErrCancelled", err)
	}
}

func TestDecodeKey(t *testing.T) {
	t.Parallel()

	cases := []struct {
		raw  []byte
		want keyEvent
	}{
		{[]byte{'\x1b', '[', 'A'}, keyUp},
		{[]byte{'\x1b', '[', 'B'}, keyDown},
		{[]byte{'\x1b', 'O', 'A'}, keyUp},
		{[]byte{'\x1b', 'O', 'B'}, keyDown},
		{[]byte{'\x1b', '[', 'H'}, keyHome},
		{[]byte{'\x1b', '[', 'F'}, keyEnd},
		{[]byte{'k'}, keyUp},
		{[]byte{'j'}, keyDown},
		{[]byte{'\r'}, keyEnter},
		{[]byte{'\n'}, keyEnter},
		{[]byte{'\x1b'}, keyCancel},
		{[]byte{0x03}, keyCancel},
		{[]byte{'q'}, keyCancel},
		{[]byte{'\x1b', '[', 'C'}, keyUnknown},
	}
	for _, tc := range cases {
		if got := decodeKey(tc.raw); got != tc.want {
			t.Errorf("decodeKey(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestArrowKeySelectNavigationAndCancel(t *testing.T) {
	t.Parallel()

	opts := []Option{
		{Value: "debian", Label: "debian", Description: "Debian 13"},
		{Value: "ubuntu", Label: "ubuntu", Description: "Ubuntu 24.04"},
		{Value: "alpine", Label: "alpine", Description: "Alpine 3.20"},
	}

	feed := func(events ...keyEvent) func() (keyEvent, error) {
		idx := 0
		return func() (keyEvent, error) {
			if idx >= len(events) {
				return keyCancel, nil
			}
			ev := events[idx]
			idx++
			return ev, nil
		}
	}

	var out bytes.Buffer
	p := New(strings.NewReader(""), &out, false)

	// Down twice -> alpine; Down once more wraps to debian; Up wraps to alpine; Enter confirms.
	got, err := p.selectWithKeyReader("Select a template:", "Template", opts, 0, 80, feed(
		keyDown, keyDown, keyDown, keyUp, keyEnter,
	))
	if err != nil || got.Value != "alpine" {
		t.Fatalf("arrow navigation got (%+v, %v), want alpine", got, err)
	}
	if !strings.Contains(out.String(), "❯") || !strings.Contains(out.String(), "\r\n") {
		t.Fatalf("expected raw-mode arrow UI with ❯ and CRLF, got %q", out.String())
	}

	// Cancel returns ErrCancelled.
	out.Reset()
	if _, err := p.selectWithKeyReader("Select a template:", "Template", opts, 0, 80, feed(keyDown, keyCancel)); !errors.Is(err, ErrCancelled) {
		t.Fatalf("cancel err = %v, want ErrCancelled", err)
	}

	// Scrolling window with >10 options + Home/End.
	many := make([]Option, 15)
	for i := range many {
		many[i] = Option{Value: fmt.Sprintf("item-%02d", i), Label: fmt.Sprintf("item-%02d", i)}
	}
	out.Reset()
	got, err = p.selectWithKeyReader("Pick item:", "Item", many, 0, 60, feed(keyEnd, keyUp, keyEnter))
	if err != nil || got.Value != "item-13" {
		t.Fatalf("scrolled select got (%+v, %v), want item-13", got, err)
	}
	if !strings.Contains(out.String(), "more") {
		t.Fatalf("expected scroll overflow indicator, got %q", out.String())
	}
}

func TestPasswordFallbackValidatesAndRetries(t *testing.T) {
	t.Parallel()

	in := strings.NewReader("short\nlong-enough-secret\n")
	var out bytes.Buffer
	p := New(in, &out, false)

	validate := func(s string) error {
		if len(s) < 8 {
			return errors.New("must be at least 8 characters")
		}
		return nil
	}
	got, err := p.Password("API key", validate)
	if err != nil || got != "long-enough-secret" {
		t.Fatalf("Password = (%q, %v), want long-enough-secret", got, err)
	}
	if !strings.Contains(out.String(), "must be at least 8 characters") {
		t.Fatalf("output missing validation reason: %q", out.String())
	}
	if strings.Count(out.String(), "API key: ") != 2 {
		t.Fatalf("expected the prompt twice, got %q", out.String())
	}
	if strings.Contains(out.String(), "long-enough-secret") || strings.Contains(out.String(), "short") {
		t.Fatalf("secret echoed: %q", out.String())
	}

	// EOF with no input cancels.
	p = New(strings.NewReader(""), &bytes.Buffer{}, false)
	if _, err := p.Password("API key", nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("EOF err = %v, want ErrCancelled", err)
	}
}

func TestPasswordKeyReader(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{"enter cr", "abc\r", "abc", nil},
		{"enter lf", "abc\n", "abc", nil},
		{"backspace 0x7f", "abd\x7fc\r", "abc", nil},
		{"backspace 0x08", "abd\x08c\r", "abc", nil},
		{"backspace on empty", "\x7fa\r", "a", nil},
		{"backspace deletes whole rune", "pä中\x7f\x7fx\r", "px", nil},
		{"multibyte kept", "密码\r", "密码", nil},
		{"ctrl-u clears", "abc\x15xy\r", "xy", nil},
		{"ctrl-c cancels", "ab\x03", "", ErrCancelled},
		{"esc cancels", "ab\x1b", "", ErrCancelled},
		{"ctrl-d empty cancels", "\x04", "", ErrCancelled},
		{"ctrl-d non-empty ignored", "ab\x04c\r", "abc", nil},
		{"other control ignored", "a\x01\x02b\r", "ab", nil},
		{"eof cancels", "abc", "", ErrCancelled},
		{"empty submit", "\r", "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := readSecret(strings.NewReader(tc.input))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPasswordFailsClosedWhenRawModeUnavailable(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "tty")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out bytes.Buffer
	p := New(strings.NewReader(""), &out, false)
	p.rawIn, p.rawOut = f, f
	p.makeRaw = func(int) (*term.State, error) { return nil, errors.New("boom") }
	// Anything readable here would be echoed; the prompt must not read it.
	p.reader = bufio.NewReader(&failReader{t})

	secret, err := p.Password("Key", nil)
	if !errors.Is(err, ErrHiddenInputUnavailable) {
		t.Fatalf("err = %v, want ErrHiddenInputUnavailable", err)
	}
	if secret != "" {
		t.Fatalf("secret = %q", secret)
	}
	if strings.Contains(out.String(), "(hidden)") || strings.Contains(out.String(), "✓") {
		t.Fatalf("output claims hidden input: %q", out.String())
	}
}

type failReader struct{ t *testing.T }

func (r *failReader) Read([]byte) (int, error) {
	r.t.Fatal("Password read input although echo could not be disabled")
	return 0, io.EOF
}

func TestKeyReaderKeepsTypedAheadKeys(t *testing.T) {
	r := keyReader{in: iotest.DataErrReader(strings.NewReader("\x1b[B\r"))}
	var got []keyEvent
	for range 3 {
		key, err := r.next()
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, key)
	}
	if want := []keyEvent{keyDown, keyEnter, keyCancel}; !slices.Equal(got, want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
	for input, want := range map[string][]keyEvent{
		"jk\x1b[A\x1bOB": {keyDown, keyUp, keyUp, keyDown},
		"\x1b[5~\r":      {keyUnknown, keyEnter},
		"\x1bx\r":        {keyUnknown, keyEnter},
		"\x1b":           {keyCancel},
	} {
		r := keyReader{in: strings.NewReader(input)}
		for i, want := range want {
			if got, err := r.next(); got != want || err != nil {
				t.Errorf("%q: key %d = %v, %v, want %v", input, i, got, err, want)
			}
		}
	}
}
