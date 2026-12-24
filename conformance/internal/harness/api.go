package harness

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"

	"github.com/felinics/kibotos-sdk/conformance/internal/control"
	"github.com/felinics/kibotos-sdk/conformance/internal/record"
)

// Report is the answer to GET /report.
type Report struct {
	record.Report
	// Uncovered names the operations no call reached with success.
	Uncovered []string `json:"uncovered"`
	// Unsent names the parameters no request sent, such as
	// "listBuilds?zone" and "createBuild.source.target".
	Unsent []string `json:"unsent"`
}

// controlAPI is what tests use to change the server and to see what it saw.
func (h *Harness) controlAPI() http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, serve func(r *http.Request, body []byte) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			var answer any
			if err == nil {
				answer, err = serve(r, body)
			}
			status := http.StatusOK
			if err != nil {
				status, answer = http.StatusBadRequest, map[string]string{"error": err.Error()}
			}
			if answer == nil {
				answer = map[string]any{}
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(answer)
		})
	}

	handle("GET /report", func(*http.Request, []byte) (any, error) { return h.report(), nil })
	handle("GET /requests", func(*http.Request, []byte) (any, error) { return h.record.Requests(), nil })
	handle("POST /reset", func(r *http.Request, _ []byte) (any, error) {
		h.sessions.Revoke("")
		h.platform.Reset()
		h.control.Reset()
		h.record.ForgetRequests()
		if r.URL.Query().Get("report") == "true" {
			h.record.ForgetReport()
		}
		return nil, nil
	})

	handle("GET /settings", func(*http.Request, []byte) (any, error) { return h.control.Settings(), nil })
	handle("PATCH /settings", func(_ *http.Request, body []byte) (any, error) { return h.control.Patch(body) })

	handle("GET /faults", func(*http.Request, []byte) (any, error) { return h.control.Faults(), nil })
	handle("DELETE /faults", func(*http.Request, []byte) (any, error) { h.control.ClearFaults(); return nil, nil })
	handle("POST /faults", func(_ *http.Request, body []byte) (any, error) {
		fault := &control.Fault{}
		if err := control.Decode(body, fault); err != nil {
			return nil, err
		}
		if fault.Operation != "" && !h.record.Knows(fault.Operation) {
			return nil, fmt.Errorf("%q is not an operation; GET /report lists them", fault.Operation)
		}
		return nil, h.control.Inject(fault)
	})

	for path, change := range map[string]func(string) int{"/sessions/expire": h.sessions.Expire, "/sessions/revoke": h.sessions.Revoke} {
		handle("POST "+path, func(_ *http.Request, body []byte) (any, error) {
			var request struct {
				WorkspaceID string `json:"workspace_id"`
			}
			if len(body) > 0 {
				if err := control.Decode(body, &request); err != nil {
					return nil, err
				}
			}
			return map[string]int{"sessions": change(request.WorkspaceID)}, nil
		})
	}

	handle("POST /workspaces/{id}/restart", func(r *http.Request, _ []byte) (any, error) {
		return nil, h.platform.Restart(r.PathValue("id"))
	})
	handle("POST /workspaces/{id}/fail", func(r *http.Request, body []byte) (any, error) {
		request := failure{Code: "guest_failed", Message: "The workspace failed because a test asked for it."}
		if err := request.read(body); err != nil {
			return nil, err
		}
		return nil, h.platform.Fail(r.PathValue("id"), request.Code, request.Message)
	})
	handle("GET /workspaces/{id}/desktop/actions", func(r *http.Request, _ []byte) (any, error) {
		inside := h.platform.Guest(r.PathValue("id"))
		if inside == nil {
			return nil, fmt.Errorf("there is no workspace %s", r.PathValue("id"))
		}
		return inside.Desktop.Actions(), nil
	})

	handle("POST /builds/fail", func(_ *http.Request, body []byte) (any, error) {
		request := failure{Code: "capacity_unavailable", Message: "The zone has no capacity for the build.", Retryable: true}
		if err := request.read(body); err != nil {
			return nil, err
		}
		h.platform.FailNextBuild(request.Code, request.Message, request.Retryable)
		return nil, nil
	})
	handle("POST /builds/{id}/fail", func(r *http.Request, body []byte) (any, error) {
		request := failure{Code: "platform_error", Message: "The build failed because a test asked for it.", Retryable: true}
		if err := request.read(body); err != nil {
			return nil, err
		}
		return nil, h.platform.FailBuild(r.PathValue("id"), request.Code, request.Message, request.Retryable)
	})
	handle("GET /builds/{id}/content", func(r *http.Request, _ []byte) (any, error) { return h.platform.BuildContent(r.PathValue("id")) })
	return mux
}

type failure struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

func (f *failure) read(body []byte) error {
	if len(body) == 0 {
		return nil
	}
	return control.Decode(body, f)
}

func (h *Harness) report() Report {
	report := Report{Report: h.record.Report(), Uncovered: []string{}, Unsent: []string{}}
	for _, operation := range report.Operations {
		if operation.Hits == 0 {
			report.Uncovered = append(report.Uncovered, operation.Name)
		}
		for _, parameter := range slices.Sorted(maps.Keys(operation.Parameters)) {
			if operation.Parameters[parameter] == 0 {
				report.Unsent = append(report.Unsent, operation.Name+parameter)
			}
		}
	}
	return report
}
