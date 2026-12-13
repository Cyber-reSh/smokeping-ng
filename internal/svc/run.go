package svc

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/kardianos/service"
)

// program connects the service manager's start and stop calls to a function that runs until its context ends.
type program struct {
	run      func(ctx context.Context) int
	stopWait time.Duration
	cancel   context.CancelFunc
	done     chan struct{}
	once     sync.Once
}

func (p *program) Start(service.Service) error {
	if p.run == nil { // a handle used only to install or query the service
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.done = make(chan struct{})
	go func() {
		code := p.run(ctx)
		close(p.done)
		if ctx.Err() == nil { // the server ended by itself: report the failure to the service manager
			os.Exit(code)
		}
	}()
	return nil
}

func (p *program) Stop(service.Service) error {
	if p.cancel == nil {
		return nil
	}
	p.once.Do(p.cancel)
	select {
	case <-p.done:
	case <-time.After(p.stopWait):
	}
	return nil
}

type logWriter struct{ log service.Logger }

func (w logWriter) Write(b []byte) (int, error) {
	_ = w.log.Info(string(b))
	return len(b), nil
}

var _ io.Writer = logWriter{}

// UnderServiceManager reports whether the process was started by the operating system's service manager.
func UnderServiceManager() bool { return !service.Interactive() }

// RunAsService runs `run` as the service `name` and returns its exit code once the manager asks it to stop.
// Log lines go to the system's service log, where Windows has no console to show them.
func RunAsService(name string, stopWait time.Duration, run func(ctx context.Context) int) int {
	p := &program{run: run, stopWait: stopWait}
	svc, err := service.New(p, &service.Config{Name: name})
	if err != nil {
		slog.Error("the service manager could not be reached", "problem", err.Error())
		return 1
	}
	if l, err := svc.Logger(nil); err == nil {
		slog.SetDefault(slog.New(slog.NewTextHandler(logWriter{l}, nil)))
	}
	if err := svc.Run(); err != nil {
		slog.Error("the service stopped with an error", "problem", err.Error())
		return 1
	}
	return 0
}
