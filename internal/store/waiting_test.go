package store

import (
	"context"
	"testing"
	"time"
)

func TestWaitingMessagesAreKeptPerChannelOldestFirst(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a, _ := s.CreateChannel(ctx, Channel{Name: "A", Scheme: "ntfy", URLSealed: "x", Enabled: true})
	b, _ := s.CreateChannel(ctx, Channel{Name: "B", Scheme: "ntfy", URLSealed: "y", Enabled: true})
	at := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	first, err := s.AddWaiting(ctx, a.ID, EventRaised, "one", "body one", at)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := s.AddWaiting(ctx, a.ID, EventCleared, "two", "body two", at.Add(time.Minute))
	_, _ = s.AddWaiting(ctx, b.ID, EventRaised, "other", "body", at)

	rows, err := s.WaitingFor(ctx, a.ID)
	if err != nil || len(rows) != 2 || rows[0].ID != first.ID || rows[1].ID != second.ID {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	if r := rows[0]; r.Title != "one" || r.Body != "body one" || r.Kind != EventRaised || !r.CreatedAt.Equal(at) || !r.NextAt.Equal(at) || r.Tries != 0 {
		t.Errorf("row = %+v", r)
	}
	if err := s.DeferWaiting(ctx, first.ID, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	rows, _ = s.WaitingFor(ctx, a.ID)
	if rows[0].Tries != 1 || !rows[0].NextAt.Equal(at.Add(time.Hour)) {
		t.Errorf("deferred row = %+v", rows[0])
	}
	counts, err := s.CountWaiting(ctx)
	if err != nil || counts[a.ID] != 2 || counts[b.ID] != 1 {
		t.Errorf("counts = %v, %v", counts, err)
	}
	ids, _ := s.WaitingChannels(ctx)
	if len(ids) != 2 {
		t.Errorf("channels with waiting messages = %v", ids)
	}
	if err := s.DeleteWaiting(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if rows, _ = s.WaitingFor(ctx, a.ID); len(rows) != 1 || rows[0].ID != second.ID {
		t.Errorf("rows after the delivery = %+v", rows)
	}
}

func TestExpireWaitingReturnsWhatItRemoves(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a, _ := s.CreateChannel(ctx, Channel{Name: "A", Scheme: "ntfy", URLSealed: "x", Enabled: true})
	at := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	_, _ = s.AddWaiting(ctx, a.ID, EventRaised, "old", "b", at)
	_, _ = s.AddWaiting(ctx, a.ID, EventRaised, "new", "b", at.Add(2*time.Hour))
	gone, err := s.ExpireWaiting(ctx, at.Add(time.Hour))
	if err != nil || len(gone) != 1 || gone[0].Title != "old" {
		t.Fatalf("expired = %+v, %v", gone, err)
	}
	if rows, _ := s.WaitingFor(ctx, a.ID); len(rows) != 1 || rows[0].Title != "new" {
		t.Errorf("left = %+v", rows)
	}
}

func TestWaitingMessagesLeaveWithTheirChannel(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	a, _ := s.CreateChannel(ctx, Channel{Name: "A", Scheme: "ntfy", URLSealed: "x", Enabled: true})
	_, _ = s.AddWaiting(ctx, a.ID, EventRaised, "t", "b", time.Now())
	_, _ = s.AddWaiting(ctx, a.ID, EventRaised, "t", "b", time.Now())
	if n, err := s.DeleteWaitingOf(ctx, a.ID); err != nil || n != 2 {
		t.Errorf("removed %d, %v", n, err)
	}
	_, _ = s.AddWaiting(ctx, a.ID, EventRaised, "t", "b", time.Now())
	if err := s.DeleteChannel(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if counts, _ := s.CountWaiting(ctx); len(counts) != 0 {
		t.Errorf("counts after the channel is gone = %v", counts)
	}
}
