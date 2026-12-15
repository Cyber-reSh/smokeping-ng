package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// dnsServer starts a DNS server on UDP and TCP of one local port and returns its address.
func dnsServer(t *testing.T, handler func(w dns.ResponseWriter, r *dns.Msg)) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := pc.LocalAddr().(*net.UDPAddr).Port
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		pc.Close()
		t.Skip("the TCP port of the UDP socket is taken")
	}
	started := make(chan struct{}, 2)
	notify := func() { started <- struct{}{} }
	udp := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(handler), NotifyStartedFunc: notify}
	tcp := &dns.Server{Listener: ln, Handler: dns.HandlerFunc(handler), NotifyStartedFunc: notify}
	go udp.ActivateAndServe()
	go tcp.ActivateAndServe()
	<-started
	<-started
	t.Cleanup(func() { udp.Shutdown(); tcp.Shutdown() })
	return fmt.Sprintf("127.0.0.1:%d", port)
}

func answerA(ip string) func(w dns.ResponseWriter, r *dns.Msg) {
	return func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		m.Answer = append(m.Answer, &dns.A{Hdr: dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.ParseIP(ip)})
		w.WriteMsg(m)
	}
}

func dnsOpts(server string, q DNSQuery) Options {
	q.Server = server
	return Options{Count: 3, PacketInterval: time.Millisecond, Timeout: time.Second, DNS: &q}
}

func runDNS(t *testing.T, address string, o Options) Result {
	t.Helper()
	res, err := NewDNS().Run(context.Background(), address, o)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestDNSAnswersAreMeasured(t *testing.T) {
	addr := dnsServer(t, answerA("203.0.113.7"))
	res := runDNS(t, "example.test", dnsOpts(addr, DNSQuery{Name: "example.test", Type: "A"}))
	if res.Sent != 3 || len(res.RTTs) != 3 || res.Note != "" {
		t.Errorf("result = %+v, want 3 values and no note", res)
	}
}

func TestDNSExpectMustMatch(t *testing.T) {
	addr := dnsServer(t, answerA("203.0.113.7"))
	if res := runDNS(t, "x", dnsOpts(addr, DNSQuery{Name: "example.test", Type: "A", Expect: "203.0.113.7"})); len(res.RTTs) != 3 {
		t.Errorf("the expected value is in the answer: %+v", res)
	}
	res := runDNS(t, "x", dnsOpts(addr, DNSQuery{Name: "example.test", Type: "A", Expect: "198.51.100.1"}))
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "does not contain 198.51.100.1") {
		t.Errorf("result = %+v, want lost with the missing value in the note", res)
	}
}

func TestDNSNXDOMAINIsLostWithTheCode(t *testing.T) {
	addr := dnsServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeNameError)
		w.WriteMsg(m)
	})
	res := runDNS(t, "x", dnsOpts(addr, DNSQuery{Name: "gone.test", Type: "A"}))
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "NXDOMAIN") {
		t.Errorf("result = %+v, want lost with NXDOMAIN in the note", res)
	}
}

func TestDNSEmptyAnswerIsLost(t *testing.T) {
	addr := dnsServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		w.WriteMsg(m)
	})
	res := runDNS(t, "x", dnsOpts(addr, DNSQuery{Name: "empty.test", Type: "A"}))
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "empty") {
		t.Errorf("result = %+v, want lost with the empty answer in the note", res)
	}
}

func TestDNSTruncatedUDPFallsBackToTCP(t *testing.T) {
	addr := dnsServer(t, func(w dns.ResponseWriter, r *dns.Msg) {
		if w.RemoteAddr().Network() == "udp" {
			m := new(dns.Msg)
			m.SetReply(r)
			m.Truncated = true
			w.WriteMsg(m)
			return
		}
		answerA("203.0.113.7")(w, r)
	})
	res := runDNS(t, "x", dnsOpts(addr, DNSQuery{Name: "big.test", Type: "A", Expect: "203.0.113.7"}))
	if len(res.RTTs) != 3 {
		t.Errorf("a truncated answer must be asked again over TCP: %+v", res)
	}
}

func TestDNSNoAnswerIsLostWithTheTimeout(t *testing.T) {
	addr := dnsServer(t, func(w dns.ResponseWriter, r *dns.Msg) {})
	o := dnsOpts(addr, DNSQuery{Name: "silent.test", Type: "A"})
	o.Count, o.Timeout = 1, 100*time.Millisecond
	res := runDNS(t, "x", o)
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "within") {
		t.Errorf("result = %+v, want lost with the time-out in the note", res)
	}
}

func TestDNSServerOfTheCheckWinsOverTheAddress(t *testing.T) {
	addr := dnsServer(t, answerA("203.0.113.7"))
	res := runDNS(t, "192.0.2.99", dnsOpts(addr, DNSQuery{Name: "example.test", Type: "A"}))
	if len(res.RTTs) != 3 {
		t.Errorf("the server named in the check must be asked: %+v", res)
	}
}

func TestDNSChoosesTheServer(t *testing.T) {
	cases := []struct {
		address string
		q       DNSQuery
		want    string
	}{
		{"10.0.0.53", DNSQuery{Name: "a.test"}, "10.0.0.53:53"},
		{"2001:db8::1", DNSQuery{Name: "a.test"}, "[2001:db8::1]:53"},
		{"a.test", DNSQuery{Resolver: "10.0.0.1"}, "10.0.0.1:53"},
		{"a.test", DNSQuery{Resolver: "10.0.0.1:5353"}, "10.0.0.1:5353"},
		{"a.test", DNSQuery{Resolver: "10.0.0.1", Server: "10.0.0.2"}, "10.0.0.2:53"},
	}
	for _, c := range cases {
		got, err := chooseServer(c.address, &c.q)
		if err != nil || got != c.want {
			t.Errorf("chooseServer(%q, %+v) = %q, %v, want %q", c.address, c.q, got, err, c.want)
		}
	}
}

func TestDNSWithoutAnyResolverReturnsAnError(t *testing.T) {
	old := resolvConfPath
	resolvConfPath = "does-not-exist.conf"
	defer func() { resolvConfPath = old }()
	_, err := NewDNS().Run(context.Background(), "example.org", Options{Count: 1, Timeout: time.Second, DNS: &DNSQuery{Type: "A"}})
	if err == nil || !strings.Contains(err.Error(), "probe.dns.resolver") {
		t.Errorf("err = %v, want a message that names the setting probe.dns.resolver", err)
	}
}

func TestDNSAnIPAddressWithoutANameNeedsOne(t *testing.T) {
	_, err := NewDNS().Run(context.Background(), "10.0.0.53", Options{Count: 1, Timeout: time.Second, DNS: &DNSQuery{Type: "A"}})
	if err == nil || !strings.Contains(err.Error(), "name") {
		t.Errorf("err = %v, want a hint that the check needs a name", err)
	}
}

func TestDNSGuardForbidsTheServer(t *testing.T) {
	addr := dnsServer(t, answerA("203.0.113.7"))
	o := dnsOpts(addr, DNSQuery{Name: "example.test", Type: "A"})
	o.Guard, _ = NetworkGuard([]string{"10.0.0.0/8"})
	res := runDNS(t, "x", o)
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "outside the networks") {
		t.Errorf("result = %+v, want lost with the refusal of the guard", res)
	}
}

func TestDNSUnknownTypeIsRefused(t *testing.T) {
	_, err := NewDNS().Run(context.Background(), "x", Options{Count: 1, Timeout: time.Second, DNS: &DNSQuery{Name: "a.test", Type: "SPF", Server: "127.0.0.1:1"}})
	if err == nil || !strings.Contains(err.Error(), "SPF") {
		t.Errorf("err = %v", err)
	}
	if errors.Is(err, context.Canceled) {
		t.Error("wrong error")
	}
}
