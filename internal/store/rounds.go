package store

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// Round is the result of one measurement round of a check. RTTs holds the answered round-trip times
// in milliseconds, sorted ascending; packets without an answer are Sent minus len(RTTs).
type Round struct {
	CheckID int64
	At      time.Time
	Sent    int
	RTTs    []float64
	// Stages is where the time went: for every stage the median over the requests of the round, in milliseconds.
	// Nil for checks that measure no stages.
	Stages map[string]float64
}

// Loss returns the share of lost packets from 0 to 1. A round without packets has no loss.
func (r Round) Loss() float64 {
	if r.Sent <= 0 {
		return 0
	}
	return float64(r.Sent-len(r.RTTs)) / float64(r.Sent)
}

// Two forms of stored round trip times exist, both in milliseconds when read:
//
//   - old: 4 bytes per value (float32). Its length is a multiple of 4. Rows written before stay like this.
//   - compact: the byte 1, the number of values, then each value as the difference to the one before in whole
//     microseconds. The values are sorted, so most differences take one or two bytes. A zero byte is added when the
//     length would be a multiple of 4, which keeps the two forms apart.
const compactRTTs = 1

func encodeRTTs(rtts []float64) []byte {
	if len(rtts) == 0 {
		return []byte{}
	}
	buf := make([]byte, 0, 2+2*len(rtts))
	buf = append(buf, compactRTTs)
	buf = binary.AppendUvarint(buf, uint64(len(rtts)))
	previous := int64(0)
	for _, v := range rtts {
		us := int64(math.Round(v * 1000))
		buf = binary.AppendVarint(buf, us-previous)
		previous = us
	}
	if len(buf)%4 == 0 {
		buf = append(buf, 0)
	}
	return buf
}

func decodeRTTs(buf []byte) []float64 {
	if len(buf)%4 == 0 {
		out := make([]float64, len(buf)/4)
		for i := range out {
			out[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[4*i:])))
		}
		return out
	}
	if buf[0] != compactRTTs {
		return []float64{}
	}
	rest := buf[1:]
	count, n := binary.Uvarint(rest)
	if n <= 0 || count > uint64(len(rest)) { // every value takes at least one byte
		return []float64{}
	}
	rest = rest[n:]
	out := make([]float64, 0, count)
	us := int64(0)
	for range count {
		d, n := binary.Varint(rest)
		if n <= 0 {
			break
		}
		rest = rest[n:]
		us += d
		out = append(out, float64(us)/1000)
	}
	return out
}

// roundedStages keeps the stages to a hundredth of a millisecond, which is as exact as the times are measured.
func roundedStages(in map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(in))
	for k, v := range in {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		out[k] = math.Round(v*100) / 100
	}
	return out
}

// AppendRound stores a round. The values are sorted before saving. Saving the same check and time twice
// replaces the earlier round.
func (s *Store) AppendRound(ctx context.Context, r Round) error {
	return s.AppendRounds(ctx, []Round{r})
}

// AppendRounds stores several rounds in one database transaction, which is much faster than one
// transaction per round when many checks finish at about the same time. Rounds with impossible numbers are
// skipped and the first of them is reported after the valid ones are saved. Rounds of a check that was deleted in the
// meantime are left out.
func (s *Store) AppendRounds(ctx context.Context, rounds []Round) error {
	var invalid error
	valid := rounds[:0:0]
	for _, r := range rounds {
		if r.Sent < 0 || len(r.RTTs) > r.Sent {
			if invalid == nil {
				invalid = apperr.New("invalid_round",
					fmt.Sprintf("A round cannot have %d answers for %d packets sent.", len(r.RTTs), r.Sent),
					"This points to a bug in the check; please report it.")
			}
			continue
		}
		valid = append(valid, r)
	}
	if len(valid) == 0 {
		return invalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx,
		"INSERT OR REPLACE INTO rounds (check_id, at, sent, rtts) SELECT id, ?, ?, ? FROM checks WHERE id = ?")
	if err != nil {
		return err
	}
	defer stmt.Close()
	stageStmt, err := tx.PrepareContext(ctx,
		"INSERT OR REPLACE INTO round_stages (check_id, at, stages) SELECT id, ?, ? FROM checks WHERE id = ?")
	if err != nil {
		return err
	}
	defer stageStmt.Close()
	for _, r := range valid {
		rtts := append([]float64(nil), r.RTTs...)
		sort.Float64s(rtts)
		if _, err := stmt.ExecContext(ctx, r.At.UnixMilli(), r.Sent, encodeRTTs(rtts), r.CheckID); err != nil {
			return err
		}
		if len(r.Stages) == 0 {
			continue
		}
		text, err := json.Marshal(roundedStages(r.Stages))
		if err != nil {
			return err
		}
		if _, err := stageStmt.ExecContext(ctx, r.At.UnixMilli(), string(text), r.CheckID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return invalid
}

// LatestRounds returns the newest n rounds of a check, newest first.
func (s *Store) LatestRounds(ctx context.Context, checkID int64, n int) ([]Round, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT at, sent, rtts FROM rounds WHERE check_id = ? ORDER BY at DESC LIMIT ?", checkID, n)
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
