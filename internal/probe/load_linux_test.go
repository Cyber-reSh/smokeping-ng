//go:build linux

package probe

import (
	"context"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// TestLoadRealICMP measures what the ping probe costs with many checks at once. It is opt-in because it
// needs ICMP sockets and runs for a while: SPNG_LOAD_CHECKS=2000 SPNG_LOAD_SECONDS=10 go test -run LoadRealICMP -v.
// SPNG_LOAD_TARGET names the address to ping (default 127.0.0.1); SPNG_LOAD_RCVBUF_KB sets the receive buffer.
func TestLoadRealICMP(t *testing.T) {
	checks := envInt("SPNG_LOAD_CHECKS", 0)
	if checks == 0 {
		t.Skip("set SPNG_LOAD_CHECKS to run the load test")
	}
	seconds := envInt("SPNG_LOAD_SECONDS", 10)
	target := os.Getenv("SPNG_LOAD_TARGET")
	if target == "" {
		target = "127.0.0.1"
	}
	opts := Options{
		Count: envInt("SPNG_LOAD_COUNT", 5), PacketInterval: 100 * time.Millisecond, Timeout: time.Second,
		ResolveCacheTTL: 5 * time.Minute, ReceiveBufferBytes: envInt("SPNG_LOAD_RCVBUF_KB", 4096) * 1024,
	}

	p := NewICMP()
	if _, err := p.Run(context.Background(), target, opts); err != nil {
		t.Skipf("ICMP is not available here: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
	defer cancel()
	var rounds, sent, answered, failed atomic.Int64
	var wg sync.WaitGroup
	cpu0 := cpuSeconds()
	start := time.Now()
	for i := 0; i < checks; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// Spread the first rounds over one round length, like the scheduler does with its offsets.
			time.Sleep(time.Duration(i) * opts.PacketInterval * time.Duration(opts.Count) / time.Duration(checks))
			for ctx.Err() == nil {
				res, err := p.Run(ctx, target, opts)
				if err != nil {
					if ctx.Err() == nil {
						failed.Add(1)
					}
					continue
				}
				rounds.Add(1)
				sent.Add(int64(res.Sent))
				answered.Add(int64(len(res.RTTs)))
			}
		}(i)
	}
	wg.Wait()
	wall := time.Since(start).Seconds()
	cpu := cpuSeconds() - cpu0
	t.Logf("checks=%d wall=%.1fs rounds=%d (%.0f/s) packets=%d answered=%.2f%% failedRounds=%d cpu=%.2fs (%.1f%% of one core) fds=%d",
		checks, wall, rounds.Load(), float64(rounds.Load())/wall, sent.Load(),
		100*float64(answered.Load())/float64(max(sent.Load(), 1)), failed.Load(), cpu, 100*cpu/wall, openFDs())
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func cpuSeconds() float64 {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return float64(ru.Utime.Sec) + float64(ru.Utime.Usec)/1e6 + float64(ru.Stime.Sec) + float64(ru.Stime.Usec)/1e6
}

func openFDs() int {
	entries, _ := os.ReadDir("/proc/self/fd")
	return len(entries)
}
