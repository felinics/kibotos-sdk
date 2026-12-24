package platform

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// newID returns an ID that looks like the ones in the contract.
func newID(prefix string) string {
	const alphabet = "0123456789abcdefghjkmnpqrstvwxyz"
	random := make([]byte, 24)
	_, _ = rand.Read(random)
	for i, value := range random {
		random[i] = alphabet[int(value)%len(alphabet)]
	}
	return prefix + "_01" + string(random)
}

// read decodes the body into a request type of the contract.
func read[T any](c *call) (T, error) {
	var value T
	if len(bytes.TrimSpace(c.body)) == 0 {
		return value, nil
	}
	if err := json.Unmarshal(c.body, &value); err != nil {
		return value, invalid("", "The request body is not valid: "+err.Error())
	}
	return value, nil
}

// sent reports whether the body has the field, null included.
func (c *call) sent(field string) bool {
	var fields map[string]json.RawMessage
	return json.Unmarshal(c.body, &fields) == nil && fields[field] != nil
}

// replay is the answer to a request with an Idempotency-Key.
type replay struct {
	request [sha256.Size]byte
	status  int
	answer  []byte
}

func newReplay(c *call, status int, answer []byte) *replay {
	return &replay{request: c.fingerprint(), status: status, answer: answer}
}

func (r *replay) matches(c *call) bool { return r.request == c.fingerprint() }

// fingerprint identifies the request apart from the order of its fields.
func (c *call) fingerprint() [sha256.Size]byte {
	canonical := c.body
	var value any
	if json.Unmarshal(c.body, &value) == nil {
		if c.operation.ID == "createBuild" {
			withoutSecrets(value)
		}
		canonical, _ = json.Marshal(value)
	}
	return sha256.Sum256([]byte(c.URL.RequestURI() + "\x00" + string(canonical)))
}

// withoutSecrets blanks the values of createBuild that are not compared.
func withoutSecrets(body any) {
	request, _ := body.(map[string]any)
	if secrets, ok := request["secrets"].(map[string]any); ok {
		for name := range secrets {
			secrets[name] = nil
		}
	}
	logins, _ := request["registry_logins"].([]any)
	for _, login := range logins {
		if login, ok := login.(map[string]any); ok {
			login["password"] = nil
		}
	}
}

// idempotencyKey returns the key under which the answer is kept, or nothing
// when the operation does not take a key or the request has none.
func (c *call) idempotencyKey() (string, error) {
	values, sent := c.Header[http.CanonicalHeaderKey("Idempotency-Key")]
	if !sent || !c.operation.Accepts("header", "Idempotency-Key") {
		return "", nil
	}
	if len(values) != 1 || len(values[0]) < 1 || len(values[0]) > 255 {
		return "", invalid("Idempotency-Key", "Idempotency-Key must be one value of 1 to 255 characters.")
	}
	return c.operation.ID + "\x00" + values[0], nil
}

// page sorts items by a key that no two of them share and cuts out the page a
// request asks for.
func page[T any](s *Server, c *call, items []T, key func(T) string) ([]T, *string, error) {
	query := c.URL.Query()
	limit := 20
	if value := query.Get("limit"); value != "" {
		limit, _ = strconv.Atoi(value)
		if limit < 1 || limit > 100 {
			return nil, nil, invalid("limit", "limit must be between 1 and 100.")
		}
	}
	limit = min(limit, s.control.Settings().PageSize)
	filter := c.filter()
	after := ""
	if token := query.Get("page_token"); token != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(token)
		last, of, ok := strings.Cut(string(decoded), "|")
		if err != nil || !ok || of != filter {
			return nil, nil, invalid("page_token", "page_token is not a token of this list with these filters.")
		}
		after = last
	}
	items = slices.DeleteFunc(slices.Clone(items), func(item T) bool { return key(item) <= after })
	slices.SortFunc(items, func(a, b T) int { return strings.Compare(key(a), key(b)) })
	if len(items) <= limit {
		return items, nil, nil
	}
	items = items[:limit]
	token := base64.RawURLEncoding.EncodeToString([]byte(key(items[limit-1]) + "|" + filter))
	return items, &token, nil
}

// byZone is the order of most lists: by zone, then from oldest to newest.
func byZone(zone string, sequence int64) string { return fmt.Sprintf("%s %016d", zone, sequence) }

// filter identifies the list a page token belongs to.
func (c *call) filter() string {
	query := c.URL.Query()
	query.Del("page_token")
	query.Del("limit")
	return c.URL.Path + "?" + url.Values(query).Encode()
}

// zones returns the zone filter and the unavailable zones a list names.
func (s *Server) listZonesOf(c *call) (string, []string, error) {
	filter := c.URL.Query().Get("zone")
	if filter != "" && zoneByID(filter) == nil {
		return "", nil, invalid("zone", "The zone does not exist.")
	}
	unavailable := []string{}
	for _, zone := range s.control.Settings().UnavailableZones {
		if filter == "" || filter == zone {
			unavailable = append(unavailable, zone)
		}
	}
	return filter, unavailable, nil
}

// listed reports whether a list with this zone filter shows a resource.
func (s *Server) listed(zone, filter string) bool {
	return (filter == "" || zone == filter) && s.reachable(zone) == nil
}

// matchesLabels applies the label.<key>=<value> filters.
func (c *call) matchesLabels(labels map[string]string) bool {
	for name, values := range c.URL.Query() {
		key, ok := strings.CutPrefix(name, "label.")
		if !ok {
			continue
		}
		if value, exists := labels[key]; !exists || slices.ContainsFunc(values, func(want string) bool { return want != value }) {
			return false
		}
	}
	return true
}

var (
	labelKey   = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,61}[a-z0-9])?$`)
	labelValue = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$`)
)

// checkLabels applies the rules for labels a client sets.
func checkLabels(labels map[string]string) error {
	if len(labels) > 64 {
		return invalid("labels", "A resource has at most 64 labels.")
	}
	for key, value := range labels {
		if !labelKey.MatchString(key) || value != "" && !labelValue.MatchString(value) {
			return invalid("labels", "The label "+strconv.Quote(key)+" does not follow the rules for labels.")
		}
	}
	return nil
}

// patchLabels merges changes into labels: null deletes a label.
func patchLabels(labels map[string]string, changes *map[string]*string) (map[string]string, error) {
	next := map[string]string{}
	for key, value := range labels {
		next[key] = value
	}
	if changes != nil {
		for key, value := range *changes {
			if value == nil {
				delete(next, key)
			} else {
				next[key] = *value
			}
		}
	}
	return next, checkLabels(next)
}

func value[T any](pointer *T, fallback T) T {
	if pointer == nil {
		return fallback
	}
	return *pointer
}

func pointer[T any](value T) *T { return &value }

// list turns an absent or null list into an empty one.
func list[T any](items *[]T) []T {
	if items == nil || *items == nil {
		return []T{}
	}
	return *items
}

func labelsOf(labels *map[string]string) map[string]string {
	if labels == nil || *labels == nil {
		return map[string]string{}
	}
	return *labels
}
