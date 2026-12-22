package detect

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brightcolor/spng/internal/probe"
)

// fakePorts answers for a map of open ports and records every question.
type fakePorts struct {
	open map[int]bool
	meet int // when set, a question is answered only once this many questions are open at the same time

	mu     sync.Mutex
	asked  []int
	allIn  chan struct{}
	lonely bool // a question waited in vain for the others
}

func (f *fakePorts) Open(_ context.Context, _ netip.Addr, port int, _ time.Duration) bool {
	f.mu.Lock()
	if f.allIn == nil {
		f.allIn = make(chan struct{})
	}
	allIn := f.allIn
	f.asked = append(f.asked, port)
	if len(f.asked) == f.meet {
		close(allIn)
	}
	f.mu.Unlock()
	if f.meet > 0 {
		select {
		case <-allIn:
		case <-time.After(10 * time.Second): // only a run that asks one port after the other gets here
			f.mu.Lock()
			f.lonely = true
			f.mu.Unlock()
		}
	}
	return f.open[port]
}

func (f *fakePorts) questions() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

func hostResolver() fakeResolver {
	return fakeResolver{answers: map[string][]netip.Addr{"h.example.de": {addr("192.0.2.1")}}}
}

func suggestWith(t *testing.T, ports PortProber, ping probe.Probe, kv map[string]string) Suggestion {
	t.Helper()
	s, err := Suggest(context.Background(), "h.example.de", hostResolver(), ping, ports, vals(t, kv))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSuggestProposesChecksForOpenPorts(t *testing.T) {
	s := suggestWith(t, &fakePorts{open: map[int]bool{22: true, 443: true}}, replies, nil)
	if len(s.Checks) != 3 {
		t.Fatalf("checks = %+v, want icmp, tcp and http", s.Checks)
	}
	ping, tcp, web := s.Checks[0], s.Checks[1], s.Checks[2]
	if ping.Kind != "icmp" || ping.Label != "Ping" {
		t.Errorf("ping proposal = %+v", ping)
	}
	if tcp.Kind != "tcp" || tcp.Label != "TCP 22" || tcp.Settings["port"] != 22 || tcp.StepSeconds != 30 || tcp.Count != 5 {
		t.Errorf("tcp proposal = %+v", tcp)
	}
	if web.Kind != "http" || web.Label != "HTTPS /" || web.Settings["scheme"] != "https" || web.Settings["port"] != 443 || web.Count != 3 {
		t.Errorf("http proposal = %+v", web)
	}
}

func TestSuggestTreatsPortsFromTheSettingsAsHTTP(t *testing.T) {
	s := suggestWith(t, &fakePorts{open: map[int]bool{8081: true}}, replies, map[string]string{"detect.http_ports": "8081", "detect.ports": "8081"})
	if len(s.Checks) != 2 || s.Checks[1].Kind != "http" || s.Checks[1].Settings["scheme"] != "http" || s.Checks[1].Settings["port"] != 8081 || s.Checks[1].Label != "HTTP :8081 /" {
		t.Errorf("checks = %+v, want an http check on port 8081", s.Checks)
	}
}

func TestSuggestIgnoresPortsThatDoNotAnswer(t *testing.T) {
	s := suggestWith(t, &fakePorts{open: map[int]bool{80: true}}, replies, nil)
	for _, c := range s.Checks {
		if c.Settings["port"] == 22 || c.Settings["port"] == 443 {
			t.Errorf("a closed port was proposed: %+v", c)
		}
	}
	if len(s.Checks) != 2 || s.Checks[1].Settings["port"] != 80 || s.Checks[1].Settings["scheme"] != "http" {
		t.Errorf("checks = %+v, want icmp and http on 80", s.Checks)
	}
}

func TestSuggestOnlyPingWhenNoPortIsOpen(t *testing.T) {
	s := suggestWith(t, &fakePorts{}, replies, nil)
	if len(s.Checks) != 1 || s.Checks[0].Kind != "icmp" || s.Checks[0].StepSeconds != 30 || s.Checks[0].Count != 20 || len(s.Notes) != 0 || !s.Reachable {
		t.Errorf("suggestion = %+v, want the single ping proposal as before", s)
	}
}

func TestSuggestWithoutAProberDoesNotLookAtPorts(t *testing.T) {
	s := suggestWith(t, nil, replies, nil)
	if len(s.Checks) != 1 {
		t.Errorf("checks = %+v, want only the ping", s.Checks)
	}
}

func TestSuggestStaysRejectedOutsideAllowedNetworks(t *testing.T) {
	p := &fakePorts{open: map[int]bool{22: true}}
	_, err := Suggest(context.Background(), "h.example.de", hostResolver(), replies, p, vals(t, map[string]string{"target.allowed_networks": "10.0.0.0/8"}))
	if err == nil || !strings.Contains(err.Error(), "target.allowed_networks") {
		t.Errorf("err = %v, want network_not_allowed as before", err)
	}
	if p.questions() != 0 {
		t.Errorf("the prober was asked %d times for an address that is not allowed", p.questions())
	}
}

func TestSuggestProbesPortsInParallel(t *testing.T) {
	// Every question waits until all three are open, so ports asked one after the other never meet.
	p := &fakePorts{open: map[int]bool{22: true, 80: true, 443: true}, meet: 3}
	suggestWith(t, p, replies, nil)
	if p.lonely {
		t.Error("the ports were asked one after the other, want them in parallel")
	}
	if p.questions() != 3 {
		t.Errorf("asked %d ports, want the 3 of detect.ports", p.questions())
	}
}

func TestSuggestSilentHostWithOpenPortIsReachable(t *testing.T) {
	silent := &probe.Fake{Results: []probe.Result{{Sent: 3}}}
	s := suggestWith(t, &fakePorts{open: map[int]bool{443: true}}, silent, nil)
	if !s.Reachable {
		t.Error("a host with an open port is reachable")
	}
	if len(s.Notes) != 1 || s.Notes[0] != "The host does not answer pings, but port 443 is open." {
		t.Errorf("notes = %v", s.Notes)
	}
}

func TestSuggestOrdersProposalsByPortNumber(t *testing.T) {
	s := suggestWith(t, &fakePorts{open: map[int]bool{443: true, 22: true, 80: true}}, replies, nil)
	var ports []any
	for _, c := range s.Checks[1:] {
		ports = append(ports, c.Settings["port"])
	}
	if len(ports) != 3 || ports[0] != 22 || ports[1] != 80 || ports[2] != 443 {
		t.Errorf("ports = %v, want 22, 80, 443", ports)
	}
}

func TestTCPProberOpensARealListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	ip := netip.MustParseAddr("127.0.0.1")
	if !(TCPProber{}).Open(context.Background(), ip, port, time.Second) {
		t.Error("an open port must be reported as open")
	}
	ln.Close()
	if (TCPProber{}).Open(context.Background(), ip, port, time.Second) {
		t.Error("a closed port must be reported as closed")
	}
}
