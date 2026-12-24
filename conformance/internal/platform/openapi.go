package platform

import (
	"encoding/json"
	"net/http"

	"gopkg.in/yaml.v3"
)

func (s *Server) openAPIOperations() map[string]handler {
	return map[string]handler{
		"getOpenAPIYAML": func(*call) (reply, error) { return reply{http.StatusOK, s.document.Source}, nil },
		"getOpenAPIJSON": func(*call) (reply, error) {
			var document map[string]any
			if err := yaml.Unmarshal(s.document.Source, &document); err != nil {
				return reply{}, err
			}
			data, err := json.Marshal(document)
			return reply{http.StatusOK, data}, err
		},
	}
}
