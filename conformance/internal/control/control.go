package control

import (
	"fmt"
	"slices"
	"sync"
)

// Control is safe for concurrent use.
type Control struct {
	mu       sync.Mutex
	settings Settings
	faults   []*Fault
}

// New returns a Control with the default settings and no faults.
func New() *Control { return &Control{settings: Defaults()} }

// Reset brings back the default settings and removes every fault.
func (c *Control) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settings, c.faults = Defaults(), nil
}

// Settings returns the current settings.
func (c *Control) Settings() Settings {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.settings
}

// Patch changes the settings a JSON object names.
func (c *Control) Patch(body []byte) (Settings, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.settings
	next.UnavailableZones = slices.Clone(c.settings.UnavailableZones)
	if err := Decode(body, &next); err != nil {
		return c.settings, err
	}
	if err := next.validate(); err != nil {
		return c.settings, fmt.Errorf("settings: %w", err)
	}
	c.settings = next
	return next, nil
}

// Inject queues a fault.
func (c *Control) Inject(fault *Fault) error {
	if err := fault.prepare(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.faults = append(c.faults, fault)
	return nil
}

// Faults returns the faults that wait for a call.
func (c *Control) Faults() []Fault {
	c.mu.Lock()
	defer c.mu.Unlock()
	faults := []Fault{}
	for _, fault := range c.faults {
		faults = append(faults, *fault)
	}
	return faults
}

// ClearFaults removes every fault.
func (c *Control) ClearFaults() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.faults = nil
}

// Take returns the fault for one call, or nil. Faults apply in the order they
// were injected.
func (c *Control) Take(operation, workspaceID string) *Fault {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, fault := range c.faults {
		if fault.Operation != operation || fault.WorkspaceID != "" && fault.WorkspaceID != workspaceID {
			continue
		}
		if fault.Skip > 0 {
			fault.Skip--
			return nil
		}
		taken := *fault
		if fault.Times > 0 {
			if fault.Times--; fault.Times == 0 {
				c.faults = slices.Delete(c.faults, i, i+1)
			}
		}
		return &taken
	}
	return nil
}
