package kibotos

import (
	"errors"
	"iter"
	"net/http"
)

// Page is one page of a list.
type Page[T any] struct {
	// Data holds the items of the page.
	Data []T `json:"data"`
	// NextPageToken asks for the next page. It is nil on the last one.
	NextPageToken *string `json:"next_page_token"`
	// UnavailableZones names the zones that did not answer. Their items are
	// missing from the list.
	UnavailableZones []string `json:"unavailable_zones,omitempty"`
}

// HasMore reports whether there is another page.
func (p *Page[T]) HasMore() bool { return p.Token() != "" }

// Token returns the token of the next page, or an empty string.
func (p *Page[T]) Token() string {
	if p == nil || p.NextPageToken == nil {
		return ""
	}
	return *p.NextPageToken
}

// errPageLoop is a list whose pages lead back to an earlier one.
var errPageLoop = errors.New("kibotos: the list does not end, because a page token came back")

// pages walks a list from the page token names.
func pages[T any](token string, list func(token string) (*Page[T], error)) iter.Seq2[*Page[T], error] {
	return func(yield func(*Page[T], error) bool) {
		seen := map[string]bool{token: true}
		for token := token; ; {
			page, err := list(token)
			if err != nil {
				yield(nil, err)
				return
			}
			next := page.Token()
			if !yield(page, nil) || next == "" {
				return
			}
			if seen[next] {
				yield(nil, errPageLoop)
				return
			}
			seen[next] = true
			token = next
		}
	}
}

// items walks the items of all pages.
func items[T any](pages iter.Seq2[*Page[T], error]) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for page, err := range pages {
			if err != nil {
				yield(*new(T), err)
				return
			}
			for _, item := range page.Data {
				if !yield(item, nil) {
					return
				}
			}
		}
	}
}

// withLabels adds the filter label.<key>=<value> for every label.
func withLabels(labels map[string]string) func(*http.Request, error) (*http.Request, error) {
	return func(req *http.Request, err error) (*http.Request, error) {
		if err != nil || len(labels) == 0 {
			return req, err
		}
		query := req.URL.Query()
		for key, value := range labels {
			query.Set("label."+key, value)
		}
		req.URL.RawQuery = query.Encode()
		return req, nil
	}
}

// optional returns nil for a zero value.
func optional[T comparable](v T) *T {
	if v == *new(T) {
		return nil
	}
	return &v
}
