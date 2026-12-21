package scheduler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/probe"
)

// TestResult is the outcome of one trial round of a check that is not saved.
type TestResult struct {
	Sent        int
	RTTs        []float64 // milliseconds
	LossPercent float64
	Note        string // the reason of the latest lost packet or request; empty when nothing was lost
	CertExpires time.Time
	// Stages is where the time went, per stage in milliseconds; nil for a ping or a DNS check.
	Stages map[string]float64
	// Answer is what the last answer of an HTTP check looked like; nil for the other kinds.
	Answer *probe.Answer
}

// Test measures one round of a check that does not exist yet (or is being edited) and stores nothing. It uses the
// settings of the kind and the own settings given, takes no place of the parallel limit and returns what a person
// needs to judge the check: the times, the loss and the reason of a loss. A name that cannot be resolved counts as a
// fully lost round with its reason in Note; a local problem (for example unreadable headers) is returned as error.
func (s *Scheduler) Test(ctx context.Context, kind, address string, settings map[string]any) (TestResult, error) {
	return s.TestFrom(ctx, kind, address, settings, "")
}

// TestFrom measures one round like Test, from the source address of a path when source is not empty.
func (s *Scheduler) TestFrom(ctx context.Context, kind, address string, settings map[string]any, source string) (TestResult, error) {
	pr := s.probes[kind]
	if !config.ValidCheckKind(kind) || pr == nil {
		return TestResult{}, apperr.New("unknown_check_kind", fmt.Sprintf("The check kind %q is not available.", kind),
			fmt.Sprintf("Use one of: %s.", strings.Join(config.CheckKinds, ", ")))
	}
	opts, err := s.options(kind, address, settings, source)
	if err != nil {
		return TestResult{}, err
	}
	if opts.Mail != nil {
		opts.Mail.Trial = true
	}
	opts.Preview = true
	if err := s.charge(ctx, kind, address, opts); err != nil {
		return TestResult{}, err
	}
	res, err := pr.Run(ctx, address, opts)
	switch {
	case err == nil:
	case errors.Is(err, probe.ErrHostUnresolvable):
		res = probe.Result{Sent: opts.Count, Note: err.Error()}
	default:
		return TestResult{}, err
	}
	out := TestResult{Sent: res.Sent, Note: res.Note, CertExpires: res.CertExpires, RTTs: make([]float64, len(res.RTTs)), Stages: probe.StagesMillis(res.Stages), Answer: res.Answer}
	for i, d := range res.RTTs {
		out.RTTs[i] = float64(d) / float64(time.Millisecond)
	}
	if res.Sent > 0 {
		out.LossPercent = float64(res.Sent-len(res.RTTs)) / float64(res.Sent) * 100
	}
	return out, nil
}
