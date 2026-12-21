package store

import (
	"database/sql"
	"path/filepath"
	"sort"
	"strconv"
	"testing"
)

// Migration 0018 moves the saved settings of the satellite, the uplinks and the alarm wait to their new names, and
// keeps a value that is already saved under a new name.
func TestMigration0018RenamesSavedSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spng.db")
	raw, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := migrationFiles.ReadDir("migrations")
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for i, name := range names {
		if name >= "0018" {
			break
		}
		body, _ := migrationFiles.ReadFile("migrations/" + name)
		if _, err := raw.Exec(string(body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := raw.Exec("PRAGMA user_version = " + strconv.Itoa(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	for key, value := range map[string]string{
		"agent.poll_seconds": "20", "paths.test_address": "192.0.2.9", "alerts.path_settle_seconds": "90",
		"agent.push_seconds": "5", "satellite.push_seconds": "8", "check.step_seconds": "60",
	} {
		if _, err := raw.Exec("INSERT INTO settings (key, value) VALUES (?, ?)", key, value); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rows, err := s.db.Query("SELECT key, value FROM settings")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		got[k] = v
	}
	want := map[string]string{
		"satellite.poll_seconds": "20", "uplink.test_address": "192.0.2.9", "alerts.place_settle_seconds": "90",
		"satellite.push_seconds": "8", "check.step_seconds": "60",
	}
	if len(got) != len(want) {
		t.Fatalf("settings = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("setting %s = %q, want %q (all: %v)", k, got[k], v, got)
		}
	}
}
