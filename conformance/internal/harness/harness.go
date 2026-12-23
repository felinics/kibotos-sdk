// Package harness puts the parts of the conformance server together and gives
// tests a control API.
package harness

import (
	"context"
	"crypto/rand"
	"errors"
	"hash/crc32"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/felinics/kibotos-sdk/conformance/internal/contract"
	"github.com/felinics/kibotos-sdk/conformance/internal/control"
	"github.com/felinics/kibotos-sdk/conformance/internal/dataplane"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
	"github.com/felinics/kibotos-sdk/conformance/internal/platform"
	"github.com/felinics/kibotos-sdk/conformance/internal/record"
)

// Ready is what a test needs to know about a running server.
type Ready struct {
	APIURL     string `json:"api_url"`
	APIKey     string `json:"api_key"`
	ControlURL string `json:"control_url"`
}

// Harness is a running server. The v1 API, the data plane and the control API
// have a port each, so that a credential sent to the wrong one is noticed.
type Harness struct {
	Ready
	control  *control.Control
	record   *record.Recorder
	platform *platform.Server
	sessions *dataplane.Server
	servers  []*http.Server
}

// Start runs a server for the contracts in a directory.
func Start(contracts string) (*Harness, error) {
	documents, err := contract.Load(contracts)
	if err != nil {
		return nil, err
	}
	services, err := guest.NewServices()
	if err != nil {
		return nil, err
	}
	h := &Harness{control: control.New(), record: record.New()}
	h.APIKey = newAPIKey()
	if h.sessions, err = dataplane.New(documents, h.APIKey, h.control, h.record, services); err != nil {
		return nil, err
	}
	var api http.Handler
	if h.platform, api, err = platform.New(documents.V1, h.APIKey, h.control, h.record, h.sessions); err != nil {
		return nil, err
	}
	for _, part := range []struct {
		url     *string
		handler http.Handler
	}{{&h.APIURL, api}, {&h.sessions.Endpoint, h.sessions}, {&h.ControlURL, h.controlAPI()}} {
		if *part.url, err = h.listen(part.handler); err != nil {
			return nil, err
		}
	}
	h.APIURL += "/v1"
	return h, nil
}

// listen serves a handler on a free loopback port and returns its origin.
func (h *Harness) listen(handler http.Handler) (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	protocols := &http.Protocols{}
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, Protocols: protocols}
	h.servers = append(h.servers, server)
	go func() {
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			log.Print(err)
		}
	}()
	return "http://" + listener.Addr().String(), nil
}

// Close stops the server at once.
func (h *Harness) Close() {
	h.sessions.Revoke("")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, server := range h.servers {
		_ = server.Shutdown(ctx)
		_ = server.Close()
	}
}

// newAPIKey returns a key in the format of real ones: kb_, 40 random
// characters and a checksum of 6. A key is only good for the server that made
// it.
func newAPIKey() string {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	random := make([]byte, 40)
	_, _ = rand.Read(random)
	for i, value := range random {
		random[i] = alphabet[int(value)%len(alphabet)]
	}
	checksum := make([]byte, 6)
	for i, rest := len(checksum)-1, crc32.ChecksumIEEE(random); i >= 0; i-- {
		checksum[i] = alphabet[rest%62]
		rest /= 62
	}
	return "kb_" + string(random) + string(checksum)
}
