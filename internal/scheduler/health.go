package scheduler

import (
	"fmt"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/config"
)

// checkStat is what the scheduler remembers about the latest rounds of one check.
type checkStat struct {
	step     time.Duration
	delay    time.Duration // how long after its slot the latest round started
	duration time.Duration // how long the latest round took
	lastSkip time.Time     // when the latest missed slot was noticed; zero when none
	seen     bool          // at least one round has started
}

// Health tells whether the scheduler keeps up with the checks it was given.
type Health struct {
	Checks      int           `json:"checks"`      // checks that have started a round
	MaxParallel int           `json:"maxParallel"` // checks that may measure at the same moment
	Late        int           `json:"late"`        // checks whose latest round started later than health.late_start_seconds
	Skipping    int           `json:"skipping"`    // checks that missed a round within health.window_minutes
	MaxDelay    time.Duration `json:"-"`           // the longest start delay among the late checks
	Utilization float64       `json:"utilization"` // share of the measuring slots in use: 0.5 is half, 1 is all
	Problems    []string      `json:"problems"`    // readable descriptions with the next step; empty when all is well
}

// stat returns the record of a check and creates it on first use. The caller holds s.mu.
func (s *Scheduler) stat(id int64, step time.Duration) *checkStat {
	st := s.stats[id]
	if st == nil {
		st = &checkStat{}
		s.stats[id] = st
	}
	st.step = step
	return st
}

// noteRound remembers when the latest round of a check started and how long it took.
func (s *Scheduler) noteRound(id int64, step, delay, duration time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stat(id, step)
	st.seen, st.delay, st.duration = true, delay, duration
}

// noteSkip remembers that a check missed at least one slot.
func (s *Scheduler) noteSkip(id int64, step time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stat(id, step).lastSkip = s.clock.Now()
}

// Health reads the state of all checks and judges it with the settings health.*.
func (s *Scheduler) Health() Health {
	s.mu.Lock()
	stats := make(map[int64]checkStat, len(s.stats))
	for id, st := range s.stats {
		stats[id] = *st
	}
	parallel := cap(s.sem)
	vals, writeProblem, others := s.vals, s.writeProblem, s.others
	s.mu.Unlock()
	if parallel == 0 {
		parallel = vals.Int("check.max_parallel")
	}
	h := assess(stats, parallel, vals, s.clock.Now())
	if writeProblem != "" {
		h.Problems = append([]string{"Finished rounds cannot be saved: " + strings.TrimSuffix(writeProblem, ".") + ". They wait in memory and are saved as soon as the database takes them; a restart loses them. Check the disk space of the data folder and whether another program holds the database."}, h.Problems...)
	}
	for _, problems := range others {
		h.Problems = append(h.Problems, problems()...)
	}
	return h
}

// AddProblems adds a part of the server whose problems count for the health as well, for example the copies of
// the database. The function returns readable descriptions with the next step, or nothing when all is well.
func (s *Scheduler) AddProblems(problems func() []string) {
	s.mu.Lock()
	s.others = append(s.others, problems)
	s.mu.Unlock()
}

// assess judges the remembered state. It has no side effects, so tests can feed it any numbers.
func assess(stats map[int64]checkStat, parallel int, vals config.Values, now time.Time) Health {
	lateAfter := vals.Duration("health.late_start_seconds")
	window := vals.Duration("health.window_minutes")
	limit := float64(vals.Int("health.utilization_warning_percent")) / 100

	h := Health{MaxParallel: parallel, Problems: []string{}}
	var busy float64
	for _, st := range stats {
		if !st.seen {
			continue
		}
		h.Checks++
		if st.step > 0 {
			busy += float64(st.duration) / float64(st.step)
		}
		if st.delay > lateAfter {
			h.Late++
			if st.delay > h.MaxDelay {
				h.MaxDelay = st.delay
			}
		}
		if !st.lastSkip.IsZero() && now.Sub(st.lastSkip) <= window {
			h.Skipping++
		}
	}
	if parallel > 0 {
		h.Utilization = busy / float64(parallel)
	}

	const next = "Raise the setting check.max_parallel (it takes effect after a restart), lengthen check.step_seconds or remove checks."
	if h.Late > 0 {
		h.Problems = append(h.Problems, fmt.Sprintf(
			"%d of %d checks started their latest round more than %d s late (up to %d s). The server cannot keep up with the measurements. %s",
			h.Late, h.Checks, int(lateAfter.Seconds()), int(h.MaxDelay.Seconds()), next))
	}
	if h.Skipping > 0 {
		h.Problems = append(h.Problems, fmt.Sprintf(
			"%d checks missed a round within the last %d minutes, which shows as a gap in their graphs. The server was paused or cannot keep up. %s",
			h.Skipping, int(window.Minutes()), next))
	}
	if h.Utilization >= limit {
		h.Problems = append(h.Problems, fmt.Sprintf(
			"The measuring slots are used to %d %% (check.max_parallel is %d). Rounds will start late soon. %s",
			int(h.Utilization*100+0.5), parallel, next))
	}
	return h
}
