package store

import (
	"context"
	"testing"
)

func TestCountChecksCountsOwnChecksOnly(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	folder := mustTarget(t, s, 0, "folder", "office", "")
	a := mustTarget(t, s, folder.ID, "host", "a", "192.0.2.1")
	b := mustTarget(t, s, folder.ID, "host", "b", "Mail.Example.org")
	c := mustTarget(t, s, 0, "host", "c", "mail.example.org")
	mustCheckWith(t, s, Check{TargetID: a.ID, Kind: "icmp", Enabled: true})
	mustCheckWith(t, s, Check{TargetID: a.ID, Kind: "tcp", Enabled: false, Settings: map[string]any{"port": float64(22)}})
	mustCheckWith(t, s, Check{TargetID: b.ID, Kind: "icmp", Enabled: true})
	mustCheckWith(t, s, Check{TargetID: c.ID, Kind: "icmp", Enabled: true})
	// a folder check reaches every host below as an inherited row; the rows are copies, the check counts once
	mustCheckWith(t, s, Check{TargetID: folder.ID, Kind: "http", Enabled: true, Settings: map[string]any{"path": "/"}})

	all, err := s.CountChecks(ctx)
	if err != nil || all != 5 {
		t.Errorf("CountChecks = %d, %v; want 5 own checks", all, err)
	}
	for addr, want := range map[string]int{"192.0.2.1": 2, "mail.example.org": 2, " MAIL.example.org ": 2, "192.0.2.99": 0} {
		got, err := s.CountChecksAt(ctx, addr)
		if err != nil || got != want {
			t.Errorf("CountChecksAt(%q) = %d, %v; want %d", addr, got, err, want)
		}
	}
}
