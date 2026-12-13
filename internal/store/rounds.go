package store

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// Round is the result of one measurement round of a check. RTTs holds the answered round-trip times
// in milliseconds, sorted ascending; packets without an answer are Sent minus len(RTTs).
type Round struct {
	CheckID int64
	At      time.Time
	Sent    int
	RTTs    []float64
}

// Loss returns the share of lost packets from 0 to 1. A round without packets has no loss.
func (r Round) Loss() float64 {
	if r.Sent <= 0 {
		return 0
	}
	return float64(r.Sent-len(r.RTTs)) / float64(r.Sent)
}

func encodeRTTs(rtts []float64) []byte {
	buf := make([]byte, 4*len(rtts))
	for i, v := range rtts {
		binary.LittleEndian.PutUint32(buf[4*i:], math.Float32bits(float32(v)))
	}
	return buf
}

func decodeRTTs(buf []byte) []float64 {
	out := make([]float64, len(buf)/4)
	for i := range out {
		out[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[4*i:])))
	}
	return out
}

// AppendRound stores a round. The values are sorted before saving. Saving the same check and time twice
// replaces the earlier round.
func (s *Store) AppendRound(ctx context.Context, r Round) error {
	if r.Sent < 0 || len(r.RTTs) > r.Sent {
		return apperr.New("invalid_round",
			fmt.Sprintf("A round cannot have %d answers for %d packets sent.", len(r.RTTs), r.Sent),
			"This points to a bug in the check; please report it.")
	}
	rtts := append([]float64(nil), r.RTTs...)
	sort.Float64s(rtts)
	_, err := s.db.ExecContext(ctx,
		"INSERT OR REPLACE INTO rounds (check_id, at, sent, rtts) VALUES (?, ?, ?, ?)",
		r.CheckID, r.At.UnixMilli(), r.Sent, encodeRTTs(rtts))
	return err
}

// Rounds returns the rounds of a check with from <= At < to, oldest first.
func (s *Store) Rounds(ctx context.Context, checkID int64, from, to time.Time) ([]Round, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT at, sent, rtts FROM rounds WHERE check_id = ? AND at >= ? AND at < ? ORDER BY at",
		checkID, from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Round
	for rows.Next() {
		r := Round{CheckID: checkID}
		var ms int64
		var blob []byte
		if err := rows.Scan(&ms, &r.Sent, &blob); err != nil {
			return nil, err
		}
		r.At = time.UnixMilli(ms).UTC()
		r.RTTs = decodeRTTs(blob)
		out = append(out, r)
	}
	return out, rows.Err()
}
