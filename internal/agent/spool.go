package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/brightcolor/spng/internal/agenthub"
)

// spoolSlack is how many lines beyond twice the waiting rounds the file may hold before it is written anew.
const spoolSlack = 20

// spool keeps the rounds that wait for the server in a file, one JSON object per line, so that they survive a restart
// of the satellite. New rounds are appended, and the file is removed once the server has everything. The file may hold
// rounds that were delivered already; the server stores a round of the same check and time only once.
type spool struct {
	path    string
	saved   int  // the oldest rounds of the buffer that are in the file
	lines   int  // rounds in the file
	rewrite bool // the file ends in the middle of a line, so nothing may be appended
	problem string
	log     *slog.Logger
}

// load reads the rounds a former run left. A line that was cut off by a crash is skipped.
func (s *spool) load() []agenthub.Round {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		s.note(err)
		return nil
	}
	var out []agenthub.Round
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var r agenthub.Round
		if json.Unmarshal(line, &r) != nil {
			s.rewrite = true
			continue
		}
		out = append(out, r)
	}
	s.saved, s.lines = len(out), len(out)
	return out
}

// forget tells the spool that the n oldest rounds left the buffer.
func (s *spool) forget(n int) { s.saved = max(0, s.saved-n) }

// save brings the file up to date with the waiting rounds, oldest first.
func (s *spool) save(waiting []agenthub.Round) {
	fresh := s.rewrite || s.lines > 2*len(waiting)+spoolSlack
	from := min(s.saved, len(waiting))
	if fresh {
		from = 0
	}
	if from == len(waiting) && !fresh {
		return
	}
	var b bytes.Buffer
	for _, r := range waiting[from:] {
		line, err := json.Marshal(r)
		if err != nil {
			continue // a round without a readable form cannot be delivered either
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	var err error
	if fresh {
		err = s.replace(b.Bytes())
	} else {
		err = s.append(b.Bytes())
	}
	s.note(err)
	if err != nil {
		s.rewrite = true // the file may end in the middle of a line
		return
	}
	if fresh {
		s.lines, s.rewrite = 0, false
	}
	s.lines += len(waiting) - from
	s.saved = len(waiting)
}

func (s *spool) append(b []byte) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	serr := f.Sync()
	return firstError(werr, serr, f.Close())
}

// replace writes the file anew in one step: after a crash there is the old file or the new one.
func (s *spool) replace(b []byte) error {
	next := *s
	next.path += ".new"
	if err := os.Remove(next.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := next.append(b); err != nil {
		return err
	}
	return os.Rename(next.path, s.path)
}

// clear removes the file after the server took everything.
func (s *spool) clear() {
	s.saved = 0
	if s.lines == 0 && !s.rewrite {
		return
	}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.note(err)
		return
	}
	s.lines, s.rewrite = 0, false
}

// note logs a problem with the file once per reason; the satellite goes on with the rounds in memory.
func (s *spool) note(err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if msg != "" && msg != s.problem {
		s.log.Warn(fmt.Sprintf("The waiting rounds cannot be kept in the file %s, so a restart of the satellite loses them. Check the folder and its rights, or change the setting buffer.", s.path), "problem", msg)
	}
	s.problem = msg
}

// SetBufferFile keeps rounds that wait for the server in the file at path as well, and takes over the rounds a former
// run left there. Call it before Run.
func (r *Runner) SetBufferFile(path string) {
	r.spool = &spool{path: path, log: r.log}
	if left := r.spool.load(); len(left) > 0 {
		r.buf.Return(left)
		r.log.Info("The satellite delivers rounds that waited for the server before its restart.", "rounds", len(left))
	}
}

// keepWaiting writes the waiting rounds to the buffer file. The caller holds r.delivering.
func (r *Runner) keepWaiting() {
	r.mu.Lock()
	keep := r.keep
	r.mu.Unlock()
	if r.spool != nil && keep > 0 {
		r.spool.save(r.buf.All())
	}
}

// stop hands over what is left. The rounds go to the file first, because the service manager may end the satellite
// while it still waits for the server.
func (r *Runner) stop() {
	r.delivering.Lock()
	r.keepWaiting()
	r.delivering.Unlock()
	r.deliver(context.Background())
}
