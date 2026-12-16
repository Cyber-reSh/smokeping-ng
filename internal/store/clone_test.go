package store

import (
	"context"
	"errors"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

func codeOf(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func mustCheckWith(t *testing.T, s *Store, c Check) Check {
	t.Helper()
	made, err := s.CreateCheck(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func TestCloneHostCopiesChecksAndRules(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a := mustTarget(t, s, 0, "host", "a", "192.0.2.1")
	ping := mustCheckWith(t, s, Check{TargetID: a.ID, Kind: "icmp", StepSeconds: 30, Enabled: true, Settings: map[string]any{"count": float64(7)}})
	mustCheckWith(t, s, Check{TargetID: a.ID, Kind: "http", Enabled: false, Settings: map[string]any{"path": "/health", "headersSealed": "SEALED"}})
	own, err := s.CreateAlertRule(ctx, AlertRule{Name: "Slow a", TargetID: a.ID, Metric: MetricMedian, RaiseAbove: 80, RaiseRounds: 3, ClearBelow: 40, ClearRounds: 2, Enabled: true, CheckKind: "http"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAlertRule(ctx, AlertRule{Name: "Everywhere", Metric: MetricLoss, RaiseAbove: 20, RaiseRounds: 3, ClearBelow: 5, ClearRounds: 3, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	addRound(t, s, ping.ID, base, 3, 1, 2, 3)
	addRound(t, s, ping.ID, base.Add(30e9), 3, 1, 2, 3)

	host, checks, rules, err := s.CloneHost(ctx, a.ID, Target{Name: "b", Address: "192.0.2.2"})
	if err != nil {
		t.Fatal(err)
	}
	if host.ID == a.ID || host.Kind != KindHost || host.Name != "b" || host.Address != "192.0.2.2" || host.ParentID != 0 {
		t.Fatalf("clone = %+v", host)
	}
	if len(checks) != 2 {
		t.Fatalf("got %d checks, want 2", len(checks))
	}
	if c := checks[0]; c.TargetID != host.ID || c.ID == ping.ID || c.Kind != "icmp" || c.StepSeconds != 30 || !c.Enabled || c.Settings["count"] != float64(7) {
		t.Errorf("ping copy = %+v", c)
	}
	if c := checks[1]; c.TargetID != host.ID || c.Kind != "http" || c.Enabled || c.Settings["path"] != "/health" || c.Settings["headersSealed"] != "SEALED" {
		t.Errorf("http copy = %+v", c)
	}
	if len(rules) != 1 {
		t.Fatalf("got %d rules, want 1", len(rules))
	}
	r := rules[0]
	if r.ID == own.ID || r.TargetID != host.ID || r.Name != "Slow a" || r.Metric != MetricMedian || r.RaiseAbove != 80 || r.RaiseRounds != 3 ||
		r.ClearBelow != 40 || r.ClearRounds != 2 || !r.Enabled || r.CheckKind != "http" {
		t.Errorf("rule copy = %+v", r)
	}
	all, err := s.ListAlertRules(ctx)
	if err != nil || len(all) != 3 {
		t.Errorf("rules after the clone = %d (%v), want 3", len(all), err)
	}
	rounds, err := s.Rounds(ctx, checks[0].ID, base.Add(-1e12), base.Add(1e12))
	if err != nil || len(rounds) != 0 {
		t.Errorf("the copy has %d rounds (%v), want none", len(rounds), err)
	}
}

func TestCloneHostPointsTheOwnAddressAtTheNewHost(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a := mustTarget(t, s, 0, "host", "a", "a.example.org")
	mustCheckWith(t, s, Check{TargetID: a.ID, Kind: "dns", Enabled: true, Settings: map[string]any{"name": "A.example.org", "type": "MX"}})
	mustCheckWith(t, s, Check{TargetID: a.ID, Kind: "http", Enabled: true, Settings: map[string]any{"serverName": "a.example.org"}})
	mustCheckWith(t, s, Check{TargetID: a.ID, Kind: "dns", Enabled: true, Settings: map[string]any{"name": "other.example.org"}})

	_, checks, _, err := s.CloneHost(ctx, a.ID, Target{Name: "b", Address: "b.example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if checks[0].Settings["name"] != "b.example.org" || checks[0].Settings["type"] != "MX" {
		t.Errorf("dns copy = %+v", checks[0].Settings)
	}
	if checks[1].Settings["serverName"] != "b.example.org" {
		t.Errorf("http copy = %+v", checks[1].Settings)
	}
	if checks[2].Settings["name"] != "other.example.org" {
		t.Errorf("a name of another host changed: %+v", checks[2].Settings)
	}
}

func TestCloneHostLeavesNothingBehindOnADuplicateName(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a := mustTarget(t, s, 0, "host", "a", "192.0.2.1")
	mustCheckWith(t, s, Check{TargetID: a.ID, Kind: "icmp", Enabled: true})
	mustTarget(t, s, 0, "host", "b", "192.0.2.3")
	targets, _ := s.ListTargets(ctx)
	checks, _ := s.ListChecks(ctx)

	_, _, _, err := s.CloneHost(ctx, a.ID, Target{Name: "B", Address: "192.0.2.2"})
	if codeOf(err) != codeOf(duplicateName("B")) {
		t.Fatalf("err = %v, want the duplicate name error", err)
	}
	targetsAfter, _ := s.ListTargets(ctx)
	checksAfter, _ := s.ListChecks(ctx)
	if len(targetsAfter) != len(targets) || len(checksAfter) != len(checks) {
		t.Errorf("targets %d → %d, checks %d → %d; want no change", len(targets), len(targetsAfter), len(checks), len(checksAfter))
	}
}

func TestCloneHostRefusesAFolder(t *testing.T) {
	s := openTemp(t)
	folder := mustTarget(t, s, 0, "folder", "F", "")
	if _, _, _, err := s.CloneHost(context.Background(), folder.ID, Target{Name: "x", Address: "192.0.2.9"}); codeOf(err) != "target_not_host" {
		t.Errorf("err = %v, want target_not_host", err)
	}
	if _, _, _, err := s.CloneHost(context.Background(), 999, Target{Name: "x", Address: "192.0.2.9"}); codeOf(err) != ErrNotFound.Code {
		t.Errorf("err = %v, want not_found", err)
	}
}

func TestCloneHostNeedsAnAddress(t *testing.T) {
	s := openTemp(t)
	a := mustTarget(t, s, 0, "host", "a", "192.0.2.1")
	if _, _, _, err := s.CloneHost(context.Background(), a.ID, Target{Name: "x", Address: "  "}); codeOf(err) != "invalid_address" {
		t.Errorf("err = %v, want invalid_address", err)
	}
}
