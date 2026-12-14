package probe

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// ErrNoPermission is returned when the operating system does not allow Smokeping-ng to open an ICMP socket.
var ErrNoPermission = apperr.New("icmp_no_permission",
	"The system does not allow Smokeping-ng to send pings.",
	"On Linux run: sudo sysctl -w net.ipv4.ping_group_range=\"0 2147483647\" (and net.ipv6.conf.all.disable_ipv6=0 for IPv6). "+
		"In Docker add the sysctl net.ipv4.ping_group_range=\"0 2147483647\" to the container. "+
		"On Windows, FreeBSD and macOS run the service as administrator or root.")

// packetConn is the part of an ICMP socket the probe needs. *icmp.PacketConn implements it.
type packetConn interface {
	WriteTo(b []byte, dst net.Addr) (int, error)
	ReadFrom(b []byte) (int, net.Addr, error)
	Close() error
}

// readBufferSetter is implemented by the sockets of the net package; the probe uses it to enlarge the
// receive buffer so that bursts of answers are not dropped.
type readBufferSetter interface{ SetReadBuffer(bytes int) error }

// icmpProbe sends the pings of all checks through one ICMP socket per address family. A reader goroutine
// per socket hands every answer to the round that sent the request, so a round costs no socket of its own.
type icmpProbe struct {
	// listen opens an ICMP socket. network is one of "udp4", "udp6", "ip4:icmp", "ip6:ipv6-icmp".
	listen func(network, address string) (packetConn, error)

	mu      sync.Mutex
	sockets [2]*socket // index 0: IPv4, index 1: IPv6; nil until the first round of that family
	closed  bool

	names namesCache
}

// NewICMP returns the ping probe. It uses unprivileged datagram sockets where the system offers them
// (Linux, macOS) and raw sockets elsewhere. The probe holds its sockets open until Close is called.
func NewICMP() Probe {
	return &icmpProbe{listen: func(network, address string) (packetConn, error) {
		c, err := icmp.ListenPacket(network, address)
		if err != nil {
			return nil, err
		}
		return c, nil
	}}
}

// Close closes the sockets. Rounds that are still running end without further answers.
func (p *icmpProbe) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for i, s := range p.sockets {
		if s != nil {
			s.conn.Close()
			p.sockets[i] = nil
		}
	}
	return nil
}

// namesCache remembers resolved host names for a while, so that a round does not ask the resolver again.
type namesCache struct {
	mu        sync.Mutex
	entries   map[string]nameEntry
	nextPrune time.Time
}

type nameEntry struct {
	ip      net.IP
	expires time.Time
}

func (c *namesCache) get(host string, now time.Time) (net.IP, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[host]
	if !ok || !now.Before(e.expires) {
		return nil, false
	}
	return e.ip, true
}

// put stores an answer for ttl. Expired entries are dropped once per ttl, so names of removed checks
// do not pile up.
func (c *namesCache) put(host string, ip net.IP, ttl time.Duration, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]nameEntry{}
	}
	if now.After(c.nextPrune) {
		for h, e := range c.entries {
			if !now.Before(e.expires) {
				delete(c.entries, h)
			}
		}
		c.nextPrune = now.Add(ttl)
	}
	c.entries[host] = nameEntry{ip: ip, expires: now.Add(ttl)}
}

// resolve turns a host name or literal address into the IP to ping, preferring the first answer of the
// resolver. With a positive ttl the answer is remembered for that long.
func (p *icmpProbe) resolve(ctx context.Context, host string, ttl time.Duration) (net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return ip, nil
	}
	if ttl > 0 {
		if ip, ok := p.names.get(host, time.Now()); ok {
			return ip, nil
		}
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addrs) == 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, apperr.New("host_unresolvable",
			fmt.Sprintf("The name %q could not be resolved to an IP address.", host),
			"Check the spelling of the name and the DNS settings of the machine running Smokeping-ng.")
	}
	if ttl > 0 {
		p.names.put(host, addrs[0].IP, ttl, time.Now())
	}
	return addrs[0].IP, nil
}

func isPermission(err error) bool {
	if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) || errors.Is(err, os.ErrPermission) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "permission denied") || strings.Contains(msg, "operation not permitted") ||
		strings.Contains(msg, "access permissions") || strings.Contains(msg, "access is denied")
}

// open tries the networks that fit the platform and the address family, unprivileged datagram first.
func (p *icmpProbe) open(v6 bool) (conn packetConn, network string, err error) {
	var candidates []struct{ network, address string }
	switch {
	case v6 && runtime.GOOS == "windows":
		candidates = append(candidates, struct{ network, address string }{"ip6:ipv6-icmp", "::"})
	case v6:
		candidates = append(candidates,
			struct{ network, address string }{"udp6", "::"},
			struct{ network, address string }{"ip6:ipv6-icmp", "::"})
	case runtime.GOOS == "windows":
		candidates = append(candidates, struct{ network, address string }{"ip4:icmp", "0.0.0.0"})
	default:
		candidates = append(candidates,
			struct{ network, address string }{"udp4", "0.0.0.0"},
			struct{ network, address string }{"ip4:icmp", "0.0.0.0"})
	}
	var last error
	for _, c := range candidates {
		conn, err := p.listen(c.network, c.address)
		if err == nil {
			return conn, c.network, nil
		}
		last = err
	}
	if isPermission(last) {
		return nil, "", ErrNoPermission
	}
	return nil, "", apperr.New("icmp_socket_failed",
		fmt.Sprintf("An ICMP socket could not be opened: %v.", last),
		"Check that the system allows ICMP and, for IPv6, that IPv6 is enabled.")
}

// socket is the ICMP socket of one address family together with the rounds that wait for answers on it.
// Every request carries the random nonce of the socket and the number of its round in the payload, so an
// answer finds its round without help from the ICMP identifier (which the Linux kernel overwrites on
// unprivileged sockets) and answers meant for other programs are ignored.
type socket struct {
	owner     *icmpProbe
	index     int
	conn      packetConn
	udp       bool
	reqType   icmp.Type
	replyType byte
	id        int
	nonce     [8]byte

	mu     sync.Mutex
	rounds map[uint64]*pingRound
	next   uint64
}

// socketFor returns the open socket of the family and opens it on first use.
func (p *icmpProbe) socketFor(v6 bool, opts Options) (*socket, error) {
	idx := 0
	if v6 {
		idx = 1
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, apperr.New("probe_closed", "The ping probe has been shut down.", "Start Smokeping-ng again.")
	}
	if s := p.sockets[idx]; s != nil {
		return s, nil
	}
	conn, network, err := p.open(v6)
	if err != nil {
		return nil, err
	}
	if opts.ReceiveBufferBytes > 0 {
		if b, ok := conn.(readBufferSetter); ok {
			_ = b.SetReadBuffer(opts.ReceiveBufferBytes) // the system may cap it; the probe works with any size
		}
	}
	s := &socket{owner: p, index: idx, conn: conn, udp: strings.HasPrefix(network, "udp"), rounds: map[uint64]*pingRound{}}
	s.reqType, s.replyType = icmp.Type(ipv4.ICMPTypeEcho), byte(ipv4.ICMPTypeEchoReply)
	if v6 {
		s.reqType, s.replyType = ipv6.ICMPTypeEchoRequest, byte(ipv6.ICMPTypeEchoReply)
	}
	var seed [10]byte
	if _, err := rand.Read(seed[:]); err != nil {
		conn.Close()
		return nil, err
	}
	copy(s.nonce[:], seed[:8])
	s.id = int(binary.BigEndian.Uint16(seed[8:]))
	p.sockets[idx] = s
	go s.readLoop()
	return s, nil
}

// readLoop hands the answers to their rounds until the socket is closed. A socket that fails otherwise is
// dropped, and the next round opens a fresh one.
func (s *socket) readLoop() {
	buf := make([]byte, 2048)
	for {
		n, _, err := s.conn.ReadFrom(buf)
		now := time.Now()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			if !errors.Is(err, net.ErrClosed) {
				slog.Warn("The ping socket failed and is opened again with the next round.", "problem", err.Error())
			}
			s.owner.drop(s)
			return
		}
		s.handle(buf[:n], now)
	}
}

// drop closes a failed socket and clears its place, unless Close or a newer socket already did.
func (p *icmpProbe) drop(s *socket) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sockets[s.index] == s {
		p.sockets[s.index] = nil
	}
	s.conn.Close()
}

// handle reads one datagram: an ICMP echo reply with our nonce and a known round number.
func (s *socket) handle(b []byte, now time.Time) {
	if len(b) < 8+len(s.nonce)+8 || b[0] != s.replyType || b[1] != 0 {
		return
	}
	data := b[8:]
	if !bytes.Equal(data[:len(s.nonce)], s.nonce[:]) {
		return
	}
	roundID := binary.BigEndian.Uint64(data[len(s.nonce):])
	s.mu.Lock()
	r := s.rounds[roundID]
	s.mu.Unlock()
	if r != nil {
		r.record(int(binary.BigEndian.Uint16(b[6:8])), now)
	}
}

// pingRound is the bookkeeping of one round: when each request left and how long its answer took.
type pingRound struct {
	timeout time.Duration
	allIn   chan struct{}

	mu       sync.Mutex
	sentAt   []time.Time
	rtt      []time.Duration // negative: no answer yet
	answered int
}

func newPingRound(count int, timeout time.Duration) *pingRound {
	r := &pingRound{timeout: timeout, allIn: make(chan struct{}), sentAt: make([]time.Time, count), rtt: make([]time.Duration, count)}
	for i := range r.rtt {
		r.rtt[i] = -1
	}
	return r
}

func (r *pingRound) sent(seq int, at time.Time) {
	r.mu.Lock()
	r.sentAt[seq] = at
	r.mu.Unlock()
}

// record notes the answer to request seq. Answers that come late or twice do not count.
func (r *pingRound) record(seq int, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if seq < 0 || seq >= len(r.rtt) || r.sentAt[seq].IsZero() || r.rtt[seq] >= 0 {
		return
	}
	d := now.Sub(r.sentAt[seq])
	if d > r.timeout {
		return
	}
	r.rtt[seq] = d
	r.answered++
	if r.answered == len(r.rtt) {
		close(r.allIn)
	}
}

func (r *pingRound) answers() []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]time.Duration, 0, r.answered)
	for _, d := range r.rtt {
		if d >= 0 {
			out = append(out, d)
		}
	}
	return out
}

// Run sends opts.Count echo requests, one every opts.PacketInterval, and collects the answers that arrive
// within opts.Timeout of their request. Cancelling ctx ends the round early with ctx.Err().
func (p *icmpProbe) Run(ctx context.Context, address string, opts Options) (Result, error) {
	if opts.Count < 1 {
		return Result{}, apperr.New("invalid_options", "A round needs at least one packet.", "Set probe.icmp.count to 1 or more.")
	}
	ip, err := p.resolve(ctx, address, opts.ResolveCacheTTL)
	if err != nil {
		return Result{}, err
	}
	v6 := ip.To4() == nil
	s, err := p.socketFor(v6, opts)
	if err != nil {
		return Result{}, err
	}

	var dst net.Addr = &net.IPAddr{IP: ip}
	if s.udp {
		dst = &net.UDPAddr{IP: ip}
	}

	r := newPingRound(opts.Count, opts.Timeout)
	s.mu.Lock()
	s.next++
	roundID := s.next
	s.rounds[roundID] = r
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.rounds, roundID)
		s.mu.Unlock()
	}()

	var payload [16]byte
	copy(payload[:], s.nonce[:])
	binary.BigEndian.PutUint64(payload[8:], roundID)

	var pause *time.Timer
	defer func() {
		if pause != nil {
			pause.Stop()
		}
	}()
	for seq := 0; seq < opts.Count; seq++ {
		wire, err := (&icmp.Message{Type: s.reqType, Code: 0, Body: &icmp.Echo{ID: s.id, Seq: seq, Data: payload[:]}}).Marshal(nil)
		if err != nil {
			return Result{}, err
		}
		r.sent(seq, time.Now())
		if _, err := s.conn.WriteTo(wire, dst); err != nil {
			// A send error counts as a lost packet; a permission problem ends the round.
			if isPermission(err) {
				return Result{}, ErrNoPermission
			}
		}
		if seq < opts.Count-1 {
			if pause == nil {
				pause = time.NewTimer(opts.PacketInterval)
			} else {
				pause.Reset(opts.PacketInterval)
			}
			select {
			case <-ctx.Done():
				return Result{}, ctx.Err()
			case <-pause.C:
			}
		}
	}

	wait := time.NewTimer(opts.Timeout)
	defer wait.Stop()
	select {
	case <-r.allIn:
	case <-wait.C:
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	return Result{Sent: opts.Count, RTTs: r.answers()}, nil
}
