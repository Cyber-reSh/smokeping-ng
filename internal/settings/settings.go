// Package settings keeps the effective settings: defaults, configuration file, environment and the values
// an administrator saved in the interface. It tells listeners when something changed.
package settings

import (
	"context"
	"fmt"
	"sync"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/store"
)

// Item describes one setting for the interface.
type Item struct {
	Key        string   `json:"key"`
	Value      string   `json:"value"`
	Default    string   `json:"default"`
	Help       string   `json:"help"`
	Type       string   `json:"type"` // "text", "number" or "list"
	Unit       string   `json:"unit,omitempty"`
	Min        *float64 `json:"min,omitempty"`
	Max        *float64 `json:"max,omitempty"`
	Options    []string `json:"options,omitempty"`
	AllowEmpty bool     `json:"allowEmpty,omitempty"`
	Restart    bool     `json:"restart,omitempty"` // a change takes effect after a restart
	Fixed      bool     `json:"fixed,omitempty"`   // set in the configuration file or the environment only
	Saved      bool     `json:"saved"`             // true when an administrator saved a value in the interface
}

// Manager resolves and stores settings.
type Manager struct {
	st     *store.Store
	file   string
	getenv func(string) string

	mu        sync.Mutex
	vals      config.Values
	saved     map[string]string
	problems  []string
	listeners []func(config.Values)
}

// New loads the settings. Saved values that are no longer valid (for example after a downgrade) are ignored and
// reported by Problems, so a bad value never keeps the server from starting.
func New(ctx context.Context, st *store.Store, file string, getenv func(string) string) (*Manager, error) {
	m := &Manager{st: st, file: file, getenv: getenv}
	if err := m.reload(ctx); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) loadSaved(ctx context.Context) (map[string]string, error) {
	rows, err := m.st.DB().QueryContext(ctx, "SELECT key, value FROM settings")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	saved := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		saved[k] = v
	}
	return saved, rows.Err()
}

func (m *Manager) reload(ctx context.Context) error {
	saved, err := m.loadSaved(ctx)
	if err != nil {
		return err
	}
	var problems []string
	valid := map[string]string{}
	for k, v := range saved {
		if k == "data.dir" { // the database that holds this value lies in the folder it names
			problems = append(problems, "The saved value of data.dir was ignored: set the data folder in the configuration file or the environment.")
			continue
		}
		if err := config.Validate(k, v); err != nil {
			problems = append(problems, fmt.Sprintf("The saved value of %s was ignored: %v", k, err))
			continue
		}
		valid[k] = v
	}
	vals, err := config.Load(m.file, m.getenv, valid)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.vals, m.saved, m.problems = vals, valid, problems
	m.mu.Unlock()
	return nil
}

// Current returns the effective settings.
func (m *Manager) Current() config.Values {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.vals
}

// Problems returns readable remarks about saved values that were ignored at load time.
func (m *Manager) Problems() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.problems...)
}

// OnChange registers a function that is called with the new values after every change.
func (m *Manager) OnChange(f func(config.Values)) {
	m.mu.Lock()
	m.listeners = append(m.listeners, f)
	m.mu.Unlock()
}

func (m *Manager) notify() {
	m.mu.Lock()
	ls := append([]func(config.Values){}, m.listeners...)
	v := m.vals
	m.mu.Unlock()
	for _, f := range ls {
		f(v)
	}
}

// Set validates and saves a value. A rejected value changes nothing.
func (m *Manager) Set(ctx context.Context, key, value string) error {
	if s, ok := config.Lookup(key); ok && s.Startup {
		return apperr.New("setting_needs_file",
			fmt.Sprintf("The setting %s is read before the program starts and cannot be saved here.", key),
			fmt.Sprintf("Set it in the configuration file or with the environment variable %s, then restart the server.", config.EnvName(key)))
	}
	if err := config.Validate(key, value); err != nil {
		return err
	}
	if _, err := m.st.DB().ExecContext(ctx,
		"INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value); err != nil {
		return err
	}
	if err := m.reload(ctx); err != nil {
		return err
	}
	m.notify()
	return nil
}

// Reset removes the saved value of a setting, so the file, the environment or the default applies again.
func (m *Manager) Reset(ctx context.Context, key string) error {
	if _, ok := config.Lookup(key); !ok {
		return config.Validate(key, "")
	}
	if _, err := m.st.DB().ExecContext(ctx, "DELETE FROM settings WHERE key = ?", key); err != nil {
		return err
	}
	if err := m.reload(ctx); err != nil {
		return err
	}
	m.notify()
	return nil
}

// Items returns every setting with its current value, for the settings page.
func (m *Manager) Items() []Item {
	m.mu.Lock()
	defer m.mu.Unlock()
	reg := config.Registry()
	out := make([]Item, 0, len(reg))
	for _, s := range reg {
		_, saved := m.saved[s.Key]
		it := Item{
			Key: s.Key, Value: m.vals.String(s.Key), Default: s.Default, Help: s.Help,
			Unit: s.Unit, Min: s.Min, Max: s.Max, Options: s.Options, AllowEmpty: s.AllowEmpty, Restart: s.Restart, Fixed: s.Startup, Saved: saved,
		}
		switch s.Kind {
		case config.KindInt:
			it.Type = "number"
		case config.KindList:
			it.Type = "list"
		default:
			it.Type = "text"
		}
		out = append(out, it)
	}
	return out
}
