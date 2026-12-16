// Package status says how a check is doing right now, from its newest rounds: answering, losing packets, silent,
// without fresh measurements or switched off. The limits come from the settings status.*.
package status

import (
	"sort"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// State is the condition of one check row.
type State string

const (
	OK       State = "ok"       // the target answers within the limits
	Degraded State = "degraded" // packets are lost or the median is above the slow limit
	Down     State = "down"     // the loss reached the down limit
	NoData   State = "nodata"   // no round is recent enough to say anything
	Off      State = "off"      // the check is switched off
)

// severity orders the states from harmless to severe; Worst picks the highest.
var severity = map[State]int{Off: 0, OK: 1, NoData: 2, Degraded: 3, Down: 4}

// Status is the state of a check row with the numbers it was derived from.
type Status struct {
	State State `json:"state"`
	// Loss is the share of lost packets over the rounds looked at, in percent.
	Loss *float64 `json:"loss,omitempty"`
	// MedianMs is the median round trip time over the answers of these rounds.
	MedianMs *float64 `json:"medianMs,omitempty"`
	// At is the time of the newest round.
	At *time.Time `json:"at,omitempty"`
	// Rounds is the number of rounds the numbers cover.
	Rounds int `json:"rounds"`
}

// Limits are the settings status.* as numbers.
type Limits struct {
	Rounds       int // the newest rounds that decide the state
	DegradedLoss int // loss in percent from which a row is degraded
	DownLoss     int // loss in percent from which a row is down
	SlowMedianMs int // median in ms above which a row is degraded; 0 switches this off
	StaleSteps   int // a newest round older than this many steps counts as no data
}

// LimitsFrom reads the limits from the settings.
func LimitsFrom(v config.Values) Limits {
	return Limits{
		Rounds:       v.Int("status.recent_rounds"),
		DegradedLoss: v.Int("status.degraded_loss_percent"),
		DownLoss:     v.Int("status.down_loss_percent"),
		SlowMedianMs: v.Int("status.slow_median_ms"),
		StaleSteps:   v.Int("status.stale_steps"),
	}
}

// Of derives the status of a row from its rounds, newest first. Only the first l.Rounds rounds count.
func Of(rounds []store.Round, enabled bool, now time.Time, step time.Duration, l Limits) Status {
	if !enabled {
		return Status{State: Off}
	}
	if len(rounds) == 0 {
		return Status{State: NoData}
	}
	newest := rounds[0].At
	st := Status{At: &newest}
	if step > 0 && l.StaleSteps > 0 && now.Sub(newest) > time.Duration(l.StaleSteps)*step {
		st.State = NoData
		return st
	}
	if l.Rounds > 0 && len(rounds) > l.Rounds {
		rounds = rounds[:l.Rounds]
	}
	sent, answers := 0, []float64{}
	for _, r := range rounds {
		if r.Sent <= 0 {
			continue
		}
		sent += r.Sent
		answers = append(answers, r.RTTs...)
	}
	st.Rounds = len(rounds)
	if sent == 0 {
		st.State = NoData
		return st
	}
	loss := 100 * float64(sent-len(answers)) / float64(sent)
	st.Loss = &loss
	if len(answers) > 0 {
		sort.Float64s(answers)
		m := median(answers)
		st.MedianMs = &m
	}
	switch {
	case loss >= float64(l.DownLoss):
		st.State = Down
	case loss >= float64(l.DegradedLoss):
		st.State = Degraded
	case l.SlowMedianMs > 0 && st.MedianMs != nil && *st.MedianMs > float64(l.SlowMedianMs):
		st.State = Degraded
	default:
		st.State = OK
	}
	return st
}

// Worst returns the most severe of the states; without any it returns NoData.
func Worst(states ...State) State {
	if len(states) == 0 {
		return NoData
	}
	worst := states[0]
	for _, s := range states[1:] {
		if severity[s] > severity[worst] {
			worst = s
		}
	}
	return worst
}

func median(sorted []float64) float64 {
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}
