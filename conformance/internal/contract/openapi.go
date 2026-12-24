package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"gopkg.in/yaml.v3"
)

// Document is an OpenAPI contract in which every object schema that lists its
// properties is closed: a property it does not list is an error. The published
// contracts leave schemas open so that a server can add to its answers, but a
// client that sends a field the contract does not know has a bug.
type Document struct {
	Source     []byte // the file as published
	Operations []*Operation
	spec       *openapi3.T
}

// Operation is one operation of a Document.
type Operation struct {
	ID     string
	Method string
	Path   string // the path template, which net/http's ServeMux understands
	Tags   []string
	// Parameters are what a client can send apart from the path and the
	// headers: "?name" is a query parameter, and ".name.name" a property of the
	// JSON body. A list adds nothing to the name of what is in it.
	Parameters []string

	spec  *openapi3.Operation
	item  *openapi3.PathItem
	query map[string]bool // whether each query parameter may repeat
	label bool            // takes label.<key>=<value>
}

// Accepts reports whether the operation declares the parameter.
func (o *Operation) Accepts(in, name string) bool {
	for _, parameters := range []openapi3.Parameters{o.spec.Parameters, o.item.Parameters} {
		for _, parameter := range parameters {
			if parameter.Value.In == in && strings.EqualFold(parameter.Value.Name, name) {
				return true
			}
		}
	}
	return false
}

func loadDocument(path string) (*Document, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var tree map[string]any
	if err := yaml.Unmarshal(source, &tree); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	closeSchemas(tree)
	data, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	spec, err := openapi3.NewLoader().LoadFromData(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	document := &Document{Source: source, spec: spec}
	for path, item := range spec.Paths.Map() {
		for method, operation := range item.Operations() {
			document.Operations = append(document.Operations, newOperation(method, path, item, operation))
		}
	}
	slices.SortFunc(document.Operations, func(a, b *Operation) int { return strings.Compare(a.ID, b.ID) })
	return document, nil
}

func newOperation(method, path string, item *openapi3.PathItem, spec *openapi3.Operation) *Operation {
	operation := &Operation{
		ID: spec.OperationID, Method: method, Path: path, Tags: spec.Tags, spec: spec, item: item,
		query: map[string]bool{},
		// The contract describes label filters in prose only.
		label: strings.Contains(spec.Description, "label.<key>=<value>"),
	}
	for _, parameters := range []openapi3.Parameters{item.Parameters, spec.Parameters} {
		for _, parameter := range parameters {
			if parameter.Value.In == openapi3.ParameterInQuery {
				operation.query[parameter.Value.Name] = parameter.Value.Schema.Value.Type.Is("array")
				operation.Parameters = append(operation.Parameters, "?"+parameter.Value.Name)
			}
		}
	}
	if operation.label {
		operation.Parameters = append(operation.Parameters, "?label")
	}
	if spec.RequestBody != nil {
		if media := spec.RequestBody.Value.Content.Get("application/json"); media != nil {
			properties(media.Schema.Value, "", func(name string) { operation.Parameters = append(operation.Parameters, name) })
		}
	}
	slices.Sort(operation.Parameters)
	operation.Parameters = slices.Compact(operation.Parameters)
	return operation
}

// properties names the properties of a schema and of what is in it.
func properties(schema *openapi3.Schema, prefix string, add func(string)) {
	for _, alternative := range slices.Concat(schema.OneOf, schema.AnyOf, schema.AllOf) {
		properties(alternative.Value, prefix, add)
	}
	if schema.Items != nil {
		properties(schema.Items.Value, prefix, add)
	}
	for name, property := range schema.Properties {
		name = prefix + "." + name
		add(name)
		properties(property.Value, name, add)
	}
}

// Sent names what a request sends in the way of Parameters. It may name more:
// the keys of a map look like properties.
func Sent(query url.Values, body []byte) []string {
	var sent []string
	for name := range query {
		if strings.HasPrefix(name, "label.") {
			name = "label"
		}
		sent = append(sent, "?"+name)
	}
	var collect func(value any, prefix string)
	collect = func(value any, prefix string) {
		switch value := value.(type) {
		case map[string]any:
			for name, property := range value {
				sent = append(sent, prefix+"."+name)
				collect(property, prefix+"."+name)
			}
		case []any:
			for _, item := range value {
				collect(item, prefix)
			}
		}
	}
	var value any
	if json.Unmarshal(body, &value) == nil {
		collect(value, "")
	}
	return sent
}

// closeSchemas forbids unlisted properties in every object schema below node.
func closeSchemas(node any) {
	switch node := node.(type) {
	case map[string]any:
		_, properties := node["properties"].(map[string]any)
		_, decided := node["additionalProperties"]
		if properties && !decided && isObject(node["type"]) {
			node["additionalProperties"] = false
		}
		for _, value := range node {
			closeSchemas(value)
		}
	case []any:
		for _, value := range node {
			closeSchemas(value)
		}
	}
}

func isObject(kind any) bool {
	if kinds, ok := kind.([]any); ok {
		return slices.Contains(kinds, any("object"))
	}
	return kind == "object"
}

var filterOptions = &openapi3filter.Options{
	MultiError:            true,
	IncludeResponseStatus: true,
	SkipSettingDefaults:   true,
	AuthenticationFunc:    openapi3filter.NoopAuthenticationFunc,
}

func (d *Document) input(r *http.Request, operation *Operation, options *openapi3filter.Options) *openapi3filter.RequestValidationInput {
	params := map[string]string{}
	for _, segment := range strings.Split(operation.Path, "/") {
		if name, ok := strings.CutPrefix(segment, "{"); ok {
			name = strings.TrimSuffix(name, "}")
			params[name] = r.PathValue(name)
		}
	}
	return &openapi3filter.RequestValidationInput{
		Request: r, PathParams: params, Options: options,
		Route: &routers.Route{Spec: d.spec, Path: operation.Path, PathItem: operation.item, Method: operation.Method, Operation: operation.spec},
	}
}

// CheckRequest returns what the request does that the contract does not
// allow. body is the whole body; with a nil body only the parameters are
// checked.
func (d *Document) CheckRequest(r *http.Request, operation *Operation, body []byte) error {
	if err := operation.checkQuery(r.URL.Query()); err != nil {
		return err
	}
	if operation.spec.RequestBody == nil && len(body) > 0 {
		return fmt.Errorf("%s takes no request body", operation.ID)
	}
	options := *filterOptions
	options.ExcludeRequestBody = body == nil
	clone := r.Clone(r.Context())
	clone.Body, clone.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	return short(openapi3filter.ValidateRequest(context.Background(), d.input(clone, operation, &options)))
}

func (o *Operation) checkQuery(query url.Values) error {
	for name, values := range query {
		if o.label && strings.HasPrefix(name, "label.") && len(name) > len("label.") {
			continue
		}
		repeats, known := o.query[name]
		switch {
		case !known:
			return fmt.Errorf("query parameter %q is not part of the contract of %s", name, o.ID)
		case !repeats && len(values) > 1:
			return fmt.Errorf("query parameter %q is given %d times", name, len(values))
		}
	}
	return nil
}

// CheckResponse returns what the answer has that the contract does not allow.
// With a nil body only the status and the headers are checked.
func (d *Document) CheckResponse(r *http.Request, operation *Operation, status int, header http.Header, body []byte) error {
	if operation.spec.Responses.Status(status) == nil && operation.spec.Responses.Default() == nil {
		return fmt.Errorf("%s declares no response with status %d", operation.ID, status)
	}
	options := *filterOptions
	options.ExcludeResponseBody = body == nil
	return short(openapi3filter.ValidateResponse(context.Background(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: d.input(r, operation, &options),
		Status:                 status, Header: header, Body: io.NopCloser(bytes.NewReader(body)), Options: &options,
	}))
}

// short reduces a validation error to one line for each problem.
func short(err error) error {
	if err == nil {
		return nil
	}
	seen := map[string]bool{}
	var messages []string
	collect(err, "", func(message string) {
		message = strings.Join(strings.Fields(message), " ")
		if !seen[message] {
			seen[message] = true
			messages = append(messages, message)
		}
	})
	return errors.New(strings.Join(messages, "; "))
}

func collect(err error, prefix string, add func(string)) {
	var multi openapi3.MultiError
	var request *openapi3filter.RequestError
	var response *openapi3filter.ResponseError
	var schema *openapi3.SchemaError
	switch {
	case errors.As(err, &request) && error(request) == err:
		where := "body"
		if request.Parameter != nil {
			where = fmt.Sprintf("%s parameter %q", request.Parameter.In, request.Parameter.Name)
		}
		if request.Err == nil {
			add(prefix + where + ": " + request.Reason)
			return
		}
		collect(request.Err, prefix+where+": ", add)
	case errors.As(err, &response) && error(response) == err:
		if response.Err == nil {
			add(prefix + "response: " + response.Reason)
			return
		}
		collect(response.Err, prefix+"response: ", add)
	case errors.As(err, &multi):
		for _, one := range multi {
			collect(one, prefix, add)
		}
	case errors.As(err, &schema):
		if at := strings.Join(schema.JSONPointer(), "."); at != "" {
			prefix += at + ": "
		}
		add(prefix + schema.Reason)
	default:
		add(prefix + err.Error())
	}
}
