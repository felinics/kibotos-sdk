package control

import "strings"

// FutureField is the field an answer has when the server pretends to be newer
// than the contract.
const FutureField = "field_from_the_future"

// FutureValue is a value of every string enum of a newer server.
const FutureValue = "value_from_the_future"

// futureEnums are the fields of v1 whose value a client only shows, so that a
// value it does not know must not stop it. The empty string is what a real
// server answers in the first three when it does not know better.
var futureEnums = map[string]string{
	"condition": "", "cause": "", "target": "",
	"memory_condition": FutureValue, "durability": FutureValue, "delivery_state": FutureValue,
}

// Future adds an unknown field to every object below value and replaces the
// enum values a client only passes on. Maps with keys of the user, such as
// labels, stay as they are.
func Future(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for key, field := range value {
			_, isText := field.(string)
			other, isEnum := futureEnums[key]
			switch {
			case key == "labels" || key == "tags" || key == "env" || key == "source" || key == "build_args":
			case isText && isEnum:
				value[key] = other
			case key == "storage_observations":
				failed, _ := field.([]any)
				value[key] = Future(append(failed, map[string]any{"observed_at": "2026-01-01T00:00:00Z", "target": "", "volume_id": nil}))
			default:
				value[key] = Future(field)
			}
		}
		value[FutureField] = map[string]any{"nested": []any{1, "two", nil}}
		return value
	case []any:
		for i := range value {
			value[i] = Future(value[i])
		}
		return value
	}
	return value
}

// Merge applies a JSON merge patch (RFC 7396).
func Merge(target, patch any) any {
	changes, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	object, ok := target.(map[string]any)
	if !ok {
		object = map[string]any{}
	}
	for key, change := range changes {
		if change == nil {
			delete(object, key)
			continue
		}
		object[key] = Merge(object[key], change)
	}
	return object
}

// FutureName turns the name of an enum, such as FAILURE_REASON, into a value a
// newer server might send.
func FutureName(prefix string) string { return prefix + "_" + strings.ToUpper("from_the_future") }
