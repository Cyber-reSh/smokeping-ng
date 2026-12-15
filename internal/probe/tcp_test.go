package probe

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func tcpOpts(port int) Options {
	return Options{Count: 3, PacketInterval: time.Millisecond, Timeout: time.Second, Port: port}
}

func portOf(addr string) int {
	_, p, _ := net.SplitHostPort(addr)
	n := 0
	for _, c := range p {
		n = n*10 + int(c-'0')
	}
	return n
}

func TestTCPMeasuresTheTimeToConnect(t *testing.T) {
	_, addr := listener(t)
	res, err := NewTCP().Run(context.Background(), "127.0.0.1", tcpOpts(portOf(addr)))
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 3 || len(res.RTTs) != 3 || res.Note != "" {
		t.Errorf("result = %+v, want 3 values and no note", res)
	}
	for _, d := range res.RTTs {
		if d < 0 || d > time.Second {
			t.Errorf("implausible time %v", d)
		}
	}
}

func closedPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := portOf(ln.Addr().String())
	ln.Close()
	return p
}

func TestTCPClosedPortIsLost(t *testing.T) {
	o := tcpOpts(closedPort(t))
	o.Count = 2
	res, err := NewTCP().Run(context.Background(), "127.0.0.1", o)
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 2 || len(res.RTTs) != 0 || !strings.Contains(res.Note, "refused") {
		t.Errorf("result = %+v, want 2 lost with a note about the refusal", res)
	}
}

func TestTCPTimeoutIsLost(t *testing.T) {
	o := tcpOpts(81)
	o.Count, o.Timeout = 1, 200*time.Millisecond
	res, err := NewTCP().Run(context.Background(), "192.0.2.1", o)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Note, "unreachable") || strings.Contains(res.Note, "No route") {
		t.Skip("this network refuses TEST-NET at once, so no time-out can be shown")
	}
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "within") {
		t.Errorf("result = %+v, want a lost connection with the time-out in the note", res)
	}
}

func TestTCPUnresolvableNameReturnsTheSentinel(t *testing.T) {
	_, err := NewTCP().Run(context.Background(), "no-such-host.invalid", tcpOpts(80))
	if !errors.Is(err, ErrHostUnresolvable) {
		t.Errorf("err = %v, want ErrHostUnresolvable", err)
	}
}

func TestTCPGuardForbidsTheAddress(t *testing.T) {
	_, addr := listener(t)
	o := tcpOpts(portOf(addr))
	o.Guard, _ = NetworkGuard([]string{"10.0.0.0/8"})
	res, err := NewTCP().Run(context.Background(), "127.0.0.1", o)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "outside the networks") {
		t.Errorf("result = %+v, want everything lost with the refusal of the guard", res)
	}
}

func TestTCPUnusableSourceAddressReturnsAnError(t *testing.T) {
	_, addr := listener(t)
	o := tcpOpts(portOf(addr))
	o.SourceAddress = "192.0.2.1"
	if _, err := NewTCP().Run(context.Background(), "127.0.0.1", o); err == nil || !strings.Contains(err.Error(), "192.0.2.1") {
		t.Errorf("err = %v, want a message that names the source address", err)
	}
}

func TestTCPStopsWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewTCP().Run(ctx, "127.0.0.1", tcpOpts(80)); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestTCPUsesTheIPVersionOfTheOptions(t *testing.T) {
	_, addr := listener(t)
	o := tcpOpts(portOf(addr))
	o.IPVersion = 6
	res, err := NewTCP().Run(context.Background(), "127.0.0.1", o)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.RTTs) != 0 {
		t.Errorf("an IPv4 address cannot be reached over IPv6, got %+v", res)
	}
}
