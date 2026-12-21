package detect

import (
	"context"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/contain"
)

// PortProber asks whether a TCP port of an address accepts connections.
type PortProber interface {
	Open(ctx context.Context, ip netip.Addr, port int, timeout time.Duration) bool
}

// TCPProber connects to the port and closes the connection at once.
type TCPProber struct{}

// Open implements PortProber.
func (TCPProber) Open(ctx context.Context, ip netip.Addr, port int, timeout time.Duration) bool {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// portList reads a list setting such as detect.ports into port numbers. The setting rules have checked the list.
func portList(vals config.Values, key string) []int {
	var out []int
	for _, item := range vals.List(key) {
		if n, err := strconv.Atoi(item); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// openPorts asks every port of detect.ports at the same time and returns the ones that answered, sorted.
func openPorts(ctx context.Context, p PortProber, ip netip.Addr, vals config.Values) []int {
	ports := portList(vals, "detect.ports")
	timeout := vals.Duration("detect.port_timeout_ms")
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		open []int
	)
	for _, port := range ports {
		wg.Add(1)
		go func(port int) {
			defer wg.Done()
			defer contain.Catch("the search for open ports")
			if p.Open(ctx, ip, port, timeout) {
				mu.Lock()
				open = append(open, port)
				mu.Unlock()
			}
		}(port)
	}
	wg.Wait()
	sort.Ints(open)
	return open
}

func contains(list []int, n int) bool {
	for _, x := range list {
		if x == n {
			return true
		}
	}
	return false
}
