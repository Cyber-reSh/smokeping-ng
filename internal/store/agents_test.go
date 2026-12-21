package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

func agentPath(t *testing.T, s *Store, name string) Path {
	t.Helper()
	p, err := s.CreatePath(context.Background(), Path{Name: name, Kind: PathAgent})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTokenIsShownOnceAndStoredAsHash(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	p := agentPath(t, s, "Office")
	token, err := s.IssueAgentToken(ctx, p.ID)
	if err != nil || !strings.HasPrefix(token, "spng_") || len(token) < 40 {
		t.Fatalf("token = %q, %v", token, err)
	}
	var stored string
	_ = s.db.QueryRowContext(ctx, "SELECT token_hash FROM paths WHERE id = ?", p.ID).Scan(&stored)
	if stored == "" || strings.Contains(stored, token[5:]) {
		t.Errorf("stored %q, want a hash that does not contain the token", stored)
	}
	got, err := s.AgentByToken(ctx, token)
	if err != nil || got.ID != p.ID || !got.HasToken {
		t.Errorf("AgentByToken = %+v, %v", got, err)
	}
}

func TestRevokedOrReplacedTokenIsRefused(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	p := agentPath(t, s, "Office")
	first, _ := s.IssueAgentToken(ctx, p.ID)
	second, _ := s.IssueAgentToken(ctx, p.ID)
	if _, err := s.AgentByToken(ctx, first); err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("old token = %v, want refused", err)
	}
	if _, err := s.AgentByToken(ctx, second); err != nil {
		t.Errorf("new token = %v", err)
	}
	if err := s.RevokeAgentToken(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AgentByToken(ctx, second); err == nil {
		t.Error("revoked token accepted")
	}
	if _, err := s.AgentByToken(ctx, ""); err == nil {
		t.Error("empty token accepted")
	}
}

func TestServerPathGetsNoToken(t *testing.T) {
	s := openTemp(t)
	if _, err := s.IssueAgentToken(context.Background(), ServerPathID); err == nil || !strings.Contains(err.Error(), "satellite") {
		t.Errorf("token for the place Server = %v, want refused", err)
	}
}

func TestContactAndSwitchesAreNoted(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	p := agentPath(t, s, "Office")
	at := time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)
	if err := s.NoteAgentContact(ctx, p.ID, at, "0.16.0", "clock off"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAgentCredentials(ctx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAgentOffline(ctx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetPath(ctx, p.ID)
	if !got.LastSeen.Equal(at) || got.AgentVersion != "0.16.0" || got.AgentProblem != "clock off" || !got.AllowCredentials || !got.Offline {
		t.Errorf("place = %+v", got)
	}
	list, _ := s.ListPaths(ctx)
	if len(list) != 2 || list[1].AgentVersion != "0.16.0" {
		t.Errorf("list = %+v", list)
	}
}
