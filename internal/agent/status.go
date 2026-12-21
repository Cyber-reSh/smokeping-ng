package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Status is what the agent tells about itself in its status file, for a page on the machine of the agent such as the
// OPNsense plugin. It never holds the token.
type Status struct {
	Version      string     `json:"version"`
	Connected    bool       `json:"connected"`              // the latest answer of the server was a success
	Checks       int        `json:"checks"`                 // checks the agent measures now
	LastContact  *time.Time `json:"lastContact,omitempty"`  // latest successful answer of the server
	LastDelivery *time.Time `json:"lastDelivery,omitempty"` // latest delivery that carried rounds
	Buffered     int        `json:"buffered"`               // rounds waiting for the server
	Problem      string     `json:"problem,omitempty"`      // latest reason the server could not be used
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// WriteStatus replaces the status file in one step: a reader sees the old or the new file, never a part.
func WriteStatus(path string, s Status) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("the folder %s cannot be created: %w", dir, err)
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".status-*.json")
	if err != nil {
		return fmt.Errorf("no file can be created in %s: %w", dir, err)
	}
	name := tmp.Name()
	_, werr := tmp.Write(append(b, '\n'))
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(name)
		return fmt.Errorf("the status cannot be written to %s: %v", name, firstError(werr, cerr))
	}
	if err := os.Chmod(name, 0o644); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("the status file %s cannot be replaced: %w", path, err)
	}
	return nil
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// SetStatusFile makes the runner write its status to path after every request for work and every delivery.
func (r *Runner) SetStatusFile(path string) {
	r.mu.Lock()
	r.statusPath = path
	r.mu.Unlock()
}

// writeStatus writes the status file when one is set. A failure is logged once per reason; the agent keeps working.
func (r *Runner) writeStatus() {
	r.mu.Lock()
	path := r.statusPath
	if path == "" {
		r.mu.Unlock()
		return
	}
	s := Status{Version: r.version, Connected: r.connected, Checks: len(r.jobs), LastContact: r.lastContact,
		LastDelivery: r.lastDelivery, Problem: r.problem, UpdatedAt: r.clock.Now().UTC()}
	r.mu.Unlock()
	s.Buffered = r.buf.Len()
	err := WriteStatus(path, s)
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	r.mu.Lock()
	changed := msg != r.statusErr
	r.statusErr = msg
	r.mu.Unlock()
	if changed && msg != "" {
		r.log.Error("The satellite cannot write its status file.", "path", path, "problem", msg)
	}
}

func timePtr(t time.Time) *time.Time {
	u := t.UTC()
	return &u
}
