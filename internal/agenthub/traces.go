package agenthub

import (
	"context"
	"sync"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/trace"
)

// TraceJob asks an agent to measure the route to an address. The agent picks it up with its next jobs and answers
// with a TraceResult.
type TraceJob struct {
	ID      int64         `json:"id"`
	Address string        `json:"address"`
	Options trace.Options `json:"options"`
}

// TraceResult is the answer of an agent to a TraceJob. Problem says why the trace could not run.
type TraceResult struct {
	ID      int64        `json:"id"`
	Result  trace.Result `json:"result"`
	Problem string       `json:"problem,omitempty"`
}

type traceQueue struct {
	mu      sync.Mutex
	next    int64
	pending map[int64][]TraceJob       // per path, not yet handed out
	waiting map[int64]chan TraceResult // per trace, until the agent answers
	owner   map[int64]int64            // the path of every waiting trace
}

func newTraceQueue() *traceQueue {
	return &traceQueue{pending: map[int64][]TraceJob{}, waiting: map[int64]chan TraceResult{}, owner: map[int64]int64{}}
}

func (q *traceQueue) take(path int64) []TraceJob {
	q.mu.Lock()
	defer q.mu.Unlock()
	jobs := q.pending[path]
	delete(q.pending, path)
	if jobs == nil {
		jobs = []TraceJob{}
	}
	return jobs
}

// agentTracer measures the route from an agent: it queues the trace and waits for the answer.
type agentTracer struct {
	q    *traceQueue
	path int64
}

// Tracer returns a trace.Tracer that measures from the agent of a path.
func (h *Hub) Tracer(path int64) trace.Tracer { return agentTracer{q: h.traces, path: path} }

func (t agentTracer) Trace(ctx context.Context, address string, opts trace.Options) (trace.Result, error) {
	t.q.mu.Lock()
	t.q.next++
	id := t.q.next
	done := make(chan TraceResult, 1)
	opts.SourceAddress = "" // the agent leaves from its own address
	t.q.pending[t.path] = append(t.q.pending[t.path], TraceJob{ID: id, Address: address, Options: opts})
	t.q.waiting[id] = done
	t.q.owner[id] = t.path
	t.q.mu.Unlock()
	defer func() {
		t.q.mu.Lock()
		delete(t.q.waiting, id)
		delete(t.q.owner, id)
		jobs := t.q.pending[t.path][:0]
		for _, j := range t.q.pending[t.path] {
			if j.ID != id {
				jobs = append(jobs, j)
			}
		}
		t.q.pending[t.path] = jobs
		t.q.mu.Unlock()
	}()
	select {
	case r := <-done:
		if r.Problem != "" {
			return trace.Result{}, apperr.New("trace_failed", r.Problem, "Check the log of the satellite.")
		}
		return r.Result, nil
	case <-ctx.Done():
		return trace.Result{}, apperr.New("trace_failed", "The satellite did not answer the trace in time.",
			"Check that the satellite runs and reaches the server; the page Satellites shows its last contact.")
	}
}

// AcceptTrace hands the answer of an agent to the trace that waits for it. Answers to traces of other paths or to
// traces nobody waits for any more are ignored.
func (h *Hub) AcceptTrace(path int64, r TraceResult) bool {
	h.traces.mu.Lock()
	defer h.traces.mu.Unlock()
	done, ok := h.traces.waiting[r.ID]
	if !ok || h.traces.owner[r.ID] != path {
		return false
	}
	select {
	case done <- r:
	default:
	}
	return true
}
