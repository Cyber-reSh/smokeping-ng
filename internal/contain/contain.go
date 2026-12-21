// Package contain keeps a bug in one piece of work from ending the whole program: a check that crashes costs its own
// round, and everything else goes on.
package contain

import (
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"

	"github.com/brightcolor/spng/internal/apperr"
)

// Do runs fn and turns a panic into an error that names the task. The log gets the cause with the stack trace; the
// error is made for people and holds neither.
func Do(task string, fn func()) (err error) {
	defer func() {
		if cause := recover(); cause != nil {
			report(task, cause)
			err = apperr.New("internal_error", fmt.Sprintf("An internal error stopped %s.", task),
				"This is a bug in Smokeping-ng; please report it with the matching lines of the log.")
		}
	}()
	fn()
	return nil
}

// Catch is for the first line of a goroutine: defer contain.Catch("a task") ends the goroutine after a panic and
// leaves the program running.
func Catch(task string) {
	if cause := recover(); cause != nil {
		report(task, cause)
	}
}

// maxReported bounds the memory for crashes that were already logged.
const maxReported = 1000

var (
	mu       sync.Mutex
	reported = map[string]bool{}
)

// report logs a crash with its stack trace, once per task and cause: a check with a bug crashes in every round.
func report(task string, cause any) {
	text := fmt.Sprint(cause)
	key := task + "\n" + text
	mu.Lock()
	known := reported[key]
	if !known {
		if len(reported) >= maxReported {
			clear(reported)
		}
		reported[key] = true
	}
	mu.Unlock()
	if known {
		return
	}
	slog.Error("A part of Smokeping-ng crashed and was stopped; everything else goes on. Please report this with the details of this line. The same crash is logged once.",
		"task", task, "cause", text, "stack", string(debug.Stack()))
}
