package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"sort"
	"testing"
)

func TestMigration0009SetsExistingRulesToPing(t *testing.T) {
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
	for _, name := range names[:8] { // the database of the version before this migration
		body, _ := migrationFiles.ReadFile("migrations/" + name)
		if _, err := raw.Exec(string(body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := raw.Exec("PRAGMA user_version = 8"); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("INSERT INTO alert_rules (name, metric, raise_above, raise_rounds, clear_below, clear_rounds, enabled, created_at) VALUES ('old', 'loss', 20, 3, 5, 3, 1, 0)"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rules, err := s.ListAlertRules(context.Background())
	if err != nil || len(rules) != 1 || rules[0].CheckKind != "icmp" {
		t.Errorf("rules = %+v (%v), want the old rule to watch ping checks only", rules, err)
	}
}

func TestRuleRoundTripKeepsTheCheckKind(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	for _, kind := range []string{"", "http"} {
		saved, err := s.CreateAlertRule(ctx, AlertRule{Name: "r" + kind, Metric: MetricLoss, RaiseAbove: 20, RaiseRounds: 3, ClearBelow: 5, ClearRounds: 3, Enabled: true, CheckKind: kind})
		if err != nil || saved.CheckKind != kind {
			t.Fatalf("created %+v (%v), want kind %q", saved, err, kind)
		}
		saved.CheckKind = "dns"
		if err := s.UpdateAlertRule(ctx, saved); err != nil {
			t.Fatal(err)
		}
		got, err := s.GetAlertRule(ctx, saved.ID)
		if err != nil || got.CheckKind != "dns" {
			t.Errorf("after the update: %+v (%v), want kind dns", got, err)
		}
	}
}
