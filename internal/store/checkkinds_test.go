package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

func TestCreateCheckAcceptsEveryKind(t *testing.T) {
	s := openTemp(t)
	host := mustTarget(t, s, 0, "host", "H", "192.0.2.1")
	for _, kind := range []string{"icmp", "tcp", "http", "dns"} {
		c, err := s.CreateCheck(context.Background(), Check{TargetID: host.ID, Kind: kind, Enabled: true})
		if err != nil {
			t.Errorf("kind %s: %v", kind, err)
			continue
		}
		got, err := s.GetCheck(context.Background(), c.ID)
		if err != nil || got.Kind != kind {
			t.Errorf("kind %s was stored as %q (%v)", kind, got.Kind, err)
		}
	}
}

func TestCreateCheckRejectsAnUnknownKindWithTheList(t *testing.T) {
	s := openTemp(t)
	host := mustTarget(t, s, 0, "host", "H", "192.0.2.1")
	_, err := s.CreateCheck(context.Background(), Check{TargetID: host.ID, Kind: "gopher", Enabled: true})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "invalid_kind" {
		t.Fatalf("err = %v, want invalid_kind", err)
	}
	if ae.Message != `The check kind "gopher" is not available.` || ae.Hint != "Use one of: icmp, tcp, http, dns, imap, jmap, pop3, smtp, ftp, ssh, sftp, redis, postgres, mysql, ldap, ntp, tls, socket." {
		t.Errorf("message = %q, hint = %q", ae.Message, ae.Hint)
	}
}

func TestDeleteCheckRemovesItsRounds(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	host := mustTarget(t, s, 0, "host", "H", "192.0.2.1")
	keep := mustCheck(t, s, host.ID)
	gone := mustCheck(t, s, host.ID)
	at := time.Unix(1_700_000_000, 0).UTC()
	rounds := []Round{{CheckID: gone.ID, At: at, Sent: 3, RTTs: []float64{1, 2, 3}}, {CheckID: keep.ID, At: at, Sent: 3, RTTs: []float64{4, 5, 6}}}
	if err := s.AppendRounds(ctx, rounds); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCheck(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	if rs, err := s.Rounds(ctx, gone.ID, at.Add(-time.Hour), at.Add(time.Hour)); err != nil || len(rs) != 1 {
		t.Errorf("rounds of the check in the trash = %v (%v), want them kept", rs, err)
	}
	if err := s.PurgeCheck(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	if rs, err := s.Rounds(ctx, gone.ID, at.Add(-time.Hour), at.Add(time.Hour)); err != nil || len(rs) != 0 {
		t.Errorf("rounds of the deleted check = %v (%v), want none", rs, err)
	}
	if rs, err := s.Rounds(ctx, keep.ID, at.Add(-time.Hour), at.Add(time.Hour)); err != nil || len(rs) != 1 {
		t.Errorf("rounds of the other check = %v (%v), want its one round", rs, err)
	}
	_, err := s.GetCheck(ctx, gone.ID)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "check_not_found" {
		t.Errorf("GetCheck after the delete: err = %v, want check_not_found", err)
	}
}

func TestDeleteCheckUnknownIDIsReadable(t *testing.T) {
	s := openTemp(t)
	err := s.DeleteCheck(context.Background(), 4711)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "check_not_found" || !strings.Contains(ae.Message, "4711") {
		t.Errorf("err = %v, want check_not_found naming the number", err)
	}
}
