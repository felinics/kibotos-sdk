package kibotos

import (
	"errors"
	"testing"
)

func TestPagesEnd(t *testing.T) {
	for name, tt := range map[string]struct {
		start string
		next  map[string]string // the token that follows
		items int
		loop  bool
	}{
		"one page":          {"", map[string]string{"": ""}, 1, false},
		"three pages":       {"", map[string]string{"": "a", "a": "b", "b": ""}, 3, false},
		"same token":        {"", map[string]string{"": "a", "a": "a"}, 2, true},
		"cycle":             {"", map[string]string{"": "a", "a": "b", "b": "a"}, 3, true},
		"back to the start": {"x", map[string]string{"x": "a", "a": "x"}, 2, true},
	} {
		got := 0
		var last error
		for _, err := range items(pages(tt.start, func(token string) (*Page[string], error) {
			next := tt.next[token]
			return &Page[string]{Data: []string{token}, NextPageToken: &next}, nil
		})) {
			if err != nil {
				last = err
				break
			}
			got++
		}
		if got != tt.items || errors.Is(last, errPageLoop) != tt.loop || !tt.loop && last != nil {
			t.Errorf("%s: %d items, %v", name, got, last)
		}
	}
}
