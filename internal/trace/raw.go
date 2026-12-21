package trace

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/contain"
	"github.com/brightcolor/spng/internal/probe"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// maxByte is the largest hop count and probe count: both travel in one byte each of the ICMP sequence number.
const maxByte = 255

// payload is the data of every test packet; routers send the start of the packet back, the marker is a courtesy
// to people who look at the traffic.
var payload = []byte("spng-path-trace!")

// rawConn is the raw ICMP socket of one trace. icmpConn implements it for real sockets, tests use a fake.
type rawConn interface {
	SetTTL(ttl int) error
	WriteTo(msg []byte, dst net.IP) error
	ReadFrom(b []byte) (n int, from net.IP, err error)
	SetReadDeadline(t time.Time) error
	Close() error
}

type resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

type rawTracer struct {
	dial       func(version int, source net.IP) (rawConn, error)
	resolver   resolver
	lookupAddr func(ctx context.Context, ip string) ([]string, error)
	now        func() time.Time
}

// NewRaw returns the tracer that sends test packets through a raw ICMP socket. Every trace opens a socket of
// its own and closes it at the end; the random identifier of the trace keeps concurrent traces apart.
func NewRaw() Tracer {
	return &rawTracer{
		dial:       dialRaw,
		resolver:   net.DefaultResolver,
		lookupAddr: net.DefaultResolver.LookupAddr,
		now:        time.Now,
	}
}

func familyOf(ip net.IP) int {
	if ip.To4() != nil {
		return 4
	}
	return 6
}

func isPermission(err error) bool {
	if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) || errors.Is(err, os.ErrPermission) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "permission denied") || strings.Contains(msg, "operation not permitted") ||
		strings.Contains(msg, "access permissions") || strings.Contains(msg, "access is denied")
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.Is(err, os.ErrDeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}

func socketFailed(err error) error {
	if isPermission(err) {
		return ErrNoPermission
	}
	return apperr.New("trace_socket_failed",
		fmt.Sprintf("The path could not be measured because of a problem with the network socket: %v.", err),
		"Check that the network of this machine is up and that it may send ICMP packets, then try again.")
}

func (o Options) check() error {
	switch {
	case o.MaxHops < 1 || o.MaxHops > maxByte:
		return optionsInvalid("trace.max_hops", o.MaxHops, maxByte)
	case o.ProbesPerHop < 1 || o.ProbesPerHop > maxByte:
		return optionsInvalid("trace.probes_per_hop", o.ProbesPerHop, maxByte)
	case o.GiveUpAfterSilentHops < 1:
		return optionsInvalid("trace.give_up_after_silent_hops", o.GiveUpAfterSilentHops, maxByte)
	case o.Timeout <= 0:
		return apperr.New("trace_options_invalid", "The trace needs a time to wait for answers that is longer than zero.",
			"Set trace.timeout_ms to a positive number.")
	}
	return nil
}

func optionsInvalid(key string, got, max int) error {
	return apperr.New("trace_options_invalid",
		fmt.Sprintf("The setting %s has the value %d, which a trace cannot use.", key, got),
		fmt.Sprintf("Use a whole number from 1 to %d.", max))
}

// sourceFor checks the source address against the IP version setting and returns it.
func sourceFor(o Options) (net.IP, error) {
	if o.SourceAddress == "" {
		return nil, nil
	}
	source := net.ParseIP(o.SourceAddress)
	if source == nil {
		return nil, apperr.New("invalid_source_address",
			fmt.Sprintf("The source address %q is not an IP address.", o.SourceAddress),
			"Enter an IPv4 or IPv6 address of this machine, or leave the setting empty.")
	}
	if o.IPVersion != 0 && o.IPVersion != familyOf(source) {
		return nil, apperr.New("source_address_mismatch",
			fmt.Sprintf("The source address %s is an IPv%d address, but the IP version is set to IPv%d only.", o.SourceAddress, familyOf(source), o.IPVersion),
			"Set the IP version to auto, or use a source address of the chosen version.")
	}
	return source, nil
}

// target turns the host into the address to trace.
func (t *rawTracer) target(ctx context.Context, host string, o Options, source net.IP) (net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if o.IPVersion != 0 && familyOf(ip) != o.IPVersion {
			return nil, apperr.New("ip_version_mismatch",
				fmt.Sprintf("The address %s is not an IPv%d address, but the IP version is set to IPv%d only.", host, o.IPVersion, o.IPVersion),
				"Set the IP version to auto, or enter an address of the chosen version.")
		}
		return ip, nil
	}
	want := o.IPVersion
	if want == 0 && source != nil {
		want = familyOf(source)
	}
	addrs, err := t.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, apperr.New(probe.ErrHostUnresolvable.Code,
			fmt.Sprintf("The name %q could not be resolved to an IP address.", host),
			probe.ErrHostUnresolvable.Hint)
	}
	for _, a := range addrs {
		a = a.Unmap()
		ip := net.IP(a.AsSlice())
		if want == 0 || familyOf(ip) == want {
			return ip, nil
		}
	}
	return nil, apperr.New(probe.ErrHostUnresolvable.Code,
		fmt.Sprintf("The name %q has no IPv%d address.", host, want),
		"Set the IP version to auto, or check the DNS records of the name.")
}

// Trace implements Tracer.
func (t *rawTracer) Trace(ctx context.Context, address string, o Options) (Result, error) {
	if err := o.check(); err != nil {
		return Result{}, err
	}
	source, err := sourceFor(o)
	if err != nil {
		return Result{}, err
	}
	dst, err := t.target(ctx, address, o, source)
	if err != nil {
		return Result{}, err
	}
	if source != nil && familyOf(source) != familyOf(dst) {
		return Result{}, apperr.New("source_address_mismatch",
			fmt.Sprintf("The source address %s is an IPv%d address, but %s is an IPv%d address.", source, familyOf(source), dst, familyOf(dst)),
			"Use a source address of the same IP version as the host, or clear the source address.")
	}
	conn, err := t.dial(familyOf(dst), source)
	if err != nil {
		// A socket cannot be bound to the address of another machine; that address is then the cause to name.
		if foreign := probe.CheckSourceAddress(o.SourceAddress); foreign != nil {
			return Result{}, foreign
		}
		return Result{}, socketFailed(err)
	}
	defer conn.Close()
	// A cancelled context ends a read that is waiting for an answer.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetReadDeadline(time.Now()) })
	defer stop()

	id := randomID()
	res := Result{Address: dst.String()}
	silent := 0
	for ttl := 1; ttl <= o.MaxHops; ttl++ {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		hop, reached, err := t.probeHop(ctx, conn, dst, id, ttl, o)
		if err != nil {
			return Result{}, err
		}
		res.Hops = append(res.Hops, hop)
		if reached {
			res.Reached = true
			break
		}
		if hop.Received == 0 {
			silent++
			if silent >= o.GiveUpAfterSilentHops {
				break
			}
		} else {
			silent = 0
		}
	}
	t.resolveNames(ctx, &res, o)
	return res, nil
}

func randomID() int {
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return int(time.Now().UnixNano() & 0xffff)
	}
	return int(binary.BigEndian.Uint16(b[:]))
}

func toMs(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// probeHop sends the test packets of one TTL together and collects the answers until all arrived or the
// time of the hop is over.
func (t *rawTracer) probeHop(ctx context.Context, c rawConn, dst net.IP, id, ttl int, o Options) (Hop, bool, error) {
	v6 := familyOf(dst) == 6
	if err := c.SetTTL(ttl); err != nil {
		return Hop{}, false, socketFailed(err)
	}
	sentAt := make(map[int]time.Time, o.ProbesPerHop)
	for p := 0; p < o.ProbesPerHop; p++ {
		seq := ttl<<8 | p
		msg, err := echoRequest(v6, id, seq)
		if err != nil {
			return Hop{}, false, socketFailed(err)
		}
		sentAt[seq] = t.now()
		if err := c.WriteTo(msg, dst); err != nil {
			if ctx.Err() != nil {
				return Hop{}, false, ctx.Err()
			}
			return Hop{}, false, socketFailed(err)
		}
	}

	answered := make(map[int]bool, o.ProbesPerHop)
	var rtts []time.Duration
	counts := map[string]int{}
	var order []string
	reached := false
	_ = c.SetReadDeadline(time.Now().Add(o.Timeout))
	buf := make([]byte, 1500)
	for len(answered) < o.ProbesPerHop {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return Hop{}, false, ctx.Err()
			}
			if isTimeout(err) {
				break
			}
			return Hop{}, false, socketFailed(err)
		}
		seq, isReply, ok := parseReply(buf[:n], v6, id)
		if !ok || seq>>8 != ttl {
			continue
		}
		start, sent := sentAt[seq]
		probeIdx := seq & 0xff
		if !sent || answered[probeIdx] {
			continue
		}
		answered[probeIdx] = true
		rtts = append(rtts, t.now().Sub(start))
		addr := from.String()
		if counts[addr] == 0 {
			order = append(order, addr)
		}
		counts[addr]++
		if isReply {
			reached = true
		}
	}

	hop := Hop{TTL: ttl, Sent: o.ProbesPerHop, Received: len(rtts)}
	hop.LossPercent = float64(hop.Sent-hop.Received) / float64(hop.Sent) * 100
	if len(rtts) > 0 {
		lo, hi, sum := rtts[0], rtts[0], time.Duration(0)
		for _, d := range rtts {
			lo, hi, sum = min(lo, d), max(hi, d), sum+d
		}
		hop.MinMs, hop.MaxMs, hop.AvgMs = toMs(lo), toMs(hi), toMs(sum/time.Duration(len(rtts)))
		best := order[0]
		for _, a := range order {
			if counts[a] > counts[best] {
				best = a
			}
		}
		hop.Address = best
	}
	return hop, reached, nil
}

func echoRequest(v6 bool, id, seq int) ([]byte, error) {
	typ := icmp.Type(ipv4.ICMPTypeEcho)
	if v6 {
		typ = ipv6.ICMPTypeEchoRequest
	}
	// The ICMPv6 checksum of a raw socket is filled in by the kernel, so no pseudo header is needed.
	return (&icmp.Message{Type: typ, Code: 0, Body: &icmp.Echo{ID: id, Seq: seq, Data: payload}}).Marshal(nil)
}

// parseReply reads an ICMP message that arrived on the raw socket. It reports the sequence number of the test
// packet the message answers, and whether the message is the echo reply of the destination. Messages that do
// not belong to this trace report ok=false.
func parseReply(b []byte, v6 bool, id int) (seq int, echoReply, ok bool) {
	proto, reply := 1, icmp.Type(ipv4.ICMPTypeEchoReply)
	if v6 {
		proto, reply = 58, ipv6.ICMPTypeEchoReply
	}
	m, err := icmp.ParseMessage(proto, b)
	if err != nil {
		return 0, false, false
	}
	switch body := m.Body.(type) {
	case *icmp.Echo:
		if m.Type != reply || body.ID != id {
			return 0, false, false
		}
		return body.Seq, true, true
	case *icmp.TimeExceeded:
		seq, ok := quotedSeq(body.Data, v6, id)
		return seq, false, ok
	}
	return 0, false, false
}

// quotedSeq finds the sequence number in the start of the original packet that a router quotes in its answer.
func quotedSeq(data []byte, v6 bool, id int) (int, bool) {
	var off int
	var echoType byte
	if v6 {
		if len(data) < 40+8 || data[0]>>4 != 6 || data[6] != 58 {
			return 0, false
		}
		off, echoType = 40, byte(ipv6.ICMPTypeEchoRequest)
	} else {
		if len(data) < 20 || data[0]>>4 != 4 {
			return 0, false
		}
		off, echoType = int(data[0]&0x0f)*4, byte(ipv4.ICMPTypeEcho)
		if off < 20 || len(data) < off+8 || data[9] != 1 {
			return 0, false
		}
	}
	if data[off] != echoType || int(binary.BigEndian.Uint16(data[off+4:])) != id {
		return 0, false
	}
	return int(binary.BigEndian.Uint16(data[off+6:])), true
}

// resolveNames looks up the names of the routers in parallel, each within the time of one hop.
func (t *rawTracer) resolveNames(ctx context.Context, res *Result, o Options) {
	if !o.ResolveNames {
		return
	}
	var wg sync.WaitGroup
	for i := range res.Hops {
		h := &res.Hops[i]
		if h.Address == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer contain.Catch("the lookup of a router name")
			c, cancel := context.WithTimeout(ctx, o.Timeout)
			defer cancel()
			if names, err := t.lookupAddr(c, h.Address); err == nil && len(names) > 0 {
				h.Name = strings.TrimSuffix(names[0], ".")
			}
		}()
	}
	wg.Wait()
}

// icmpConn is the real raw socket.
type icmpConn struct {
	c  *icmp.PacketConn
	v6 bool
}

func dialRaw(version int, source net.IP) (rawConn, error) {
	network, addr := "ip4:icmp", "0.0.0.0"
	if version == 6 {
		network, addr = "ip6:ipv6-icmp", "::"
	}
	if source != nil {
		addr = source.String()
	}
	c, err := icmp.ListenPacket(network, addr)
	if err != nil {
		return nil, err
	}
	return &icmpConn{c: c, v6: version == 6}, nil
}

func (c *icmpConn) SetTTL(ttl int) error {
	if c.v6 {
		if p := c.c.IPv6PacketConn(); p != nil {
			return p.SetHopLimit(ttl)
		}
	} else if p := c.c.IPv4PacketConn(); p != nil {
		return p.SetTTL(ttl)
	}
	return errors.New("the socket cannot set the hop limit")
}

func (c *icmpConn) WriteTo(msg []byte, dst net.IP) error {
	_, err := c.c.WriteTo(msg, &net.IPAddr{IP: dst})
	return err
}

func (c *icmpConn) ReadFrom(b []byte) (int, net.IP, error) {
	n, addr, err := c.c.ReadFrom(b)
	if err != nil {
		return 0, nil, err
	}
	if ip, ok := addr.(*net.IPAddr); ok {
		return n, ip.IP, nil
	}
	return n, nil, nil
}

func (c *icmpConn) SetReadDeadline(t time.Time) error { return c.c.SetReadDeadline(t) }
func (c *icmpConn) Close() error                      { return c.c.Close() }
