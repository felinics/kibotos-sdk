// Package control holds what a test changes about the server: its settings and
// the faults it injects.
package control

import (
	"bytes"
	"encoding/json"
	"errors"
	"time"
)

// Settings change how the whole server behaves. PATCH /settings changes the
// ones it names, POST /reset brings the defaults back.
type Settings struct {
	// PageSize is the most items a page holds, whatever limit a client asks
	// for. It is small so that every list has more than one page.
	PageSize int `json:"page_size"`
	// TransitionMillis is how long a workspace or volume stays in a status
	// such as creating.
	TransitionMillis int `json:"transition_ms"`
	// SessionSeconds is the lifetime of a new session.
	SessionSeconds float64 `json:"session_ttl_seconds"`
	// MaxRequestBodyBytes is reported by new sessions and enforced in front of
	// the data plane. Zero means no limit.
	MaxRequestBodyBytes int64 `json:"max_request_body_bytes"`
	// HeartbeatMillis is the time between two heartbeats of an idle stream.
	HeartbeatMillis int `json:"heartbeat_ms"`
	// PingMillis is the time after which an idle service connection gets a
	// WebSocket ping.
	PingMillis int `json:"ping_ms"`
	// ReplayBytes is how much output of each channel a process keeps for a
	// resumed Attach.
	ReplayBytes int `json:"replay_bytes"`
	// DiskBytes is how much file content one workspace holds before a write
	// fails because the storage is full.
	DiskBytes int64 `json:"disk_bytes"`
	// BuildStartSeconds is how long a build waits to be started.
	BuildStartSeconds float64 `json:"build_start_seconds"`
	// BuildLogBytes is how much of the end of its log is kept once a build has
	// ended.
	BuildLogBytes int `json:"build_log_bytes"`
	// UnavailableZones cannot be reached: lists leave them out and name them.
	UnavailableZones []string `json:"unavailable_zones"`
	// Future makes the server answer things the contract does not have: unknown
	// fields in every answer, unknown events in every stream, and values
	// outside an enum, the empty string included, where a client only passes
	// them on. None of it counts as a violation.
	Future bool `json:"future"`
}

// Defaults are the settings at start and after a reset.
func Defaults() Settings {
	return Settings{
		PageSize: 2, TransitionMillis: 30, SessionSeconds: 600, MaxRequestBodyBytes: 1 << 20,
		HeartbeatMillis: 1000, PingMillis: 30000, ReplayBytes: 1 << 20, DiskBytes: 256 << 20,
		BuildStartSeconds: 3600, BuildLogBytes: 100 << 10,
		UnavailableZones: []string{},
	}
}

// Transition is TransitionMillis as a duration.
func (s Settings) Transition() time.Duration {
	return time.Duration(s.TransitionMillis) * time.Millisecond
}

// SessionLifetime is SessionSeconds as a duration.
func (s Settings) SessionLifetime() time.Duration {
	return time.Duration(s.SessionSeconds * float64(time.Second))
}

// Heartbeat is HeartbeatMillis as a duration.
func (s Settings) Heartbeat() time.Duration {
	return time.Duration(s.HeartbeatMillis) * time.Millisecond
}

// Ping is PingMillis as a duration.
func (s Settings) Ping() time.Duration { return time.Duration(s.PingMillis) * time.Millisecond }

func (s Settings) validate() error {
	switch {
	case s.PageSize < 1:
		return errors.New("page_size must be at least 1")
	case s.TransitionMillis < 0, s.SessionSeconds <= 0, s.MaxRequestBodyBytes < 0, s.DiskBytes < 0, s.ReplayBytes < 0, s.BuildStartSeconds <= 0, s.BuildLogBytes < 1:
		return errors.New("a duration or size is out of range")
	case s.HeartbeatMillis < 1, s.PingMillis < 1:
		return errors.New("heartbeat_ms and ping_ms must be at least 1")
	}
	return nil
}

// Decode reads a JSON object and refuses fields target does not have.
func Decode(body []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
