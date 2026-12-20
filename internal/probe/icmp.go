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
	"net/netip"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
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
	sockets map[socketKey]*socket // opened with the first round that needs the family and source address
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
	for k, s := range p.sockets {
		s.conn.Close()
		delete(p.sockets, k)
	}
	return nil
}

// namesCache remembers resolved host names for a while, so that a round does not ask the resolver again.
type namesCache struct {
	mu        sync.Mutex
	entries   map[string]nameEntry
	nextPrune time.Time
}

// socketKey names a socket: the address family and the local address it is bound to ("" for any).
type socketKey struct {
	v6     bool
	source string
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

func familyName(version int) string {
	if version == 6 {
		return "IPv6"
	}
	return "IPv4"
}

// matches reports whether ip belongs to the IP version (4 or 6); version 0 takes every address.
func matches(ip net.IP, version int) bool {
	switch version {
	case 4:
		return ip.To4() != nil
	case 6:
		return ip.To4() == nil
	}
	return true
}

// resolve turns a host name or literal address into the IP to ping, taking the first answer of the resolver
// that belongs to the IP version (0: any). With a positive ttl the answer is remembered for that long.
func (p *icmpProbe) resolve(ctx context.Context, host string, version int, ttl time.Duration) (net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if !matches(ip, version) {
			return nil, apperr.New("ip_version_mismatch",
				fmt.Sprintf("The address %s is not an %s address, but this check is set to %s only.", host, familyName(version), familyName(version)),
				"Set the IP version of the check to auto, or enter an address of the chosen version.")
		}
		return ip, nil
	}
	key := fmt.Sprintf("%s|%d", host, version)
	if ttl > 0 {
		if ip, ok := p.names.get(key, time.Now()); ok {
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
	for _, a := range addrs {
		if matches(a.IP, version) {
			if ttl > 0 {
				p.names.put(key, a.IP, ttl, time.Now())
			}
			return a.IP, nil
		}
	}
	return nil, apperr.New("host_unresolvable",
		fmt.Sprintf("The name %q has no %s address.", host, familyName(version)),
		"Set the IP version of the check to auto, or check the DNS records of the name.")
}

// wantedVersion combines the IP version and the source address of a round: the source address decides the
// version when none is set, and a source address of the other version is refused.
func wantedVersion(opts Options) (version int, source net.IP, err error) {
	version = opts.IPVersion
	if opts.SourceAddress == "" {
		return version, nil, nil
	}
	source = net.ParseIP(opts.SourceAddress)
	if source == nil {
		return 0, nil, apperr.New("invalid_source_address",
			fmt.Sprintf("The source address %q is not an IP address.", opts.SourceAddress),
			"Enter an IPv4 or IPv6 address of this machine, or leave the field empty.")
	}
	have := 6
	if source.To4() != nil {
		have = 4
	}
	if version != 0 && version != have {
		return 0, nil, apperr.New("source_address_mismatch",
			fmt.Sprintf("The source address %s is an %s address, but this check is set to %s only.", opts.SourceAddress, familyName(have), familyName(version)),
			"Set the IP version of the check to auto, or use a source address of the chosen version.")
	}
	return have, source, nil
}

// sendReason is the cause of a send error without the addresses around it, for example "network is unreachable".
func sendReason(err error) error {
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(err) {
		err = inner
	}
	return err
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
func (p *icmpProbe) open(v6 bool, source string) (conn packetConn, network string, err error) {
	var candidates []struct{ network, address string }
	any4, any6 := "0.0.0.0", "::"
	if source != "" {
		any4, any6 = source, source
	}
	switch {
	case v6 && runtime.GOOS == "windows":
		candidates = append(candidates, struct{ network, address string }{"ip6:ipv6-icmp", any6})
	case v6:
		candidates = append(candidates,
			struct{ network, address string }{"udp6", any6},
			struct{ network, address string }{"ip6:ipv6-icmp", any6})
	case runtime.GOOS == "windows":
		candidates = append(candidates, struct{ network, address string }{"ip4:icmp", any4})
	default:
		candidates = append(candidates,
			struct{ network, address string }{"udp4", any4},
			struct{ network, address string }{"ip4:icmp", any4})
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
	if source != "" {
		return nil, "", apperr.New("source_address_unusable",
			fmt.Sprintf("Pings cannot leave from the source address %s: %v.", source, last),
			"Use an address that is assigned to a network interface of this machine, or clear the source address.")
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
	key       socketKey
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

// socketFor returns the open socket for the family and source address and opens it on first use.
func (p *icmpProbe) socketFor(v6 bool, source string, opts Options) (*socket, error) {
	key := socketKey{v6: v6, source: source}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, apperr.New("probe_closed", "The ping probe has been shut down.", "Start Smokeping-ng again.")
	}
	if s := p.sockets[key]; s != nil {
		return s, nil
	}
	conn, network, err := p.open(v6, source)
	if err != nil {
		return nil, err
	}
	if opts.ReceiveBufferBytes > 0 {
		if b, ok := conn.(readBufferSetter); ok {
			_ = b.SetReadBuffer(opts.ReceiveBufferBytes) // the system may cap it; the probe works with any size
		}
	}
	s := &socket{owner: p, key: key, conn: conn, udp: strings.HasPrefix(network, "udp"), rounds: map[uint64]*pingRound{}}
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
	if p.sockets == nil {
		p.sockets = map[socketKey]*socket{}
	}
	p.sockets[key] = s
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
	if p.sockets[s.key] == s {
		delete(p.sockets, s.key)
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

// Upper bounds of a ping round. The settings use them, and the probe applies them where it takes the memory.
const (
	MaxPingCount  = 100
	MaxPacketSize = 1400
)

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
	r := &pingRound{timeout: timeout, allIn: make(chan struct{})}
	// One entry per ping, at most MaxPingCount whatever the settings say.
	for i := 0; i < count && i < MaxPingCount; i++ {
		r.sentAt = append(r.sentAt, time.Time{})
		r.rtt = append(r.rtt, -1)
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
	version, source, err := wantedVersion(opts)
	if err != nil {
		return Result{}, err
	}
	ip, err := p.resolve(ctx, address, version, opts.ResolveCacheTTL)
	if err != nil {
		return Result{}, err
	}
	// A ping has no connection the guard could watch, so the address it goes to is judged here, before any packet.
	if opts.Guard != nil {
		if a, ok := netip.AddrFromSlice(ip); ok {
			if err := opts.Guard(a); err != nil {
				return Result{}, err
			}
		}
	}
	v6 := ip.To4() == nil
	sourceKey := ""
	if source != nil {
		sourceKey = source.String()
	}
	s, err := p.socketFor(v6, sourceKey, opts)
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

	// The first 16 bytes carry the marker; the rest of the packet is filled with a counting pattern like ping does.
	var space [MaxPacketSize]byte // a fixed size, whatever the settings say
	payload := space[:max(min(opts.PacketSize, MaxPacketSize), 16)]
	for i := 16; i < len(payload); i++ {
		payload[i] = byte(i)
	}
	copy(payload, s.nonce[:])
	binary.BigEndian.PutUint64(payload[8:], roundID)

	var pause *time.Timer
	defer func() {
		if pause != nil {
			pause.Stop()
		}
	}()
	unsent, sendProblem := 0, error(nil)
	for seq := 0; seq < opts.Count; seq++ {
		wire, err := (&icmp.Message{Type: s.reqType, Code: 0, Body: &icmp.Echo{ID: s.id, Seq: seq, Data: payload}}).Marshal(nil)
		if err != nil {
			return Result{}, err
		}
		r.sent(seq, time.Now())
		if _, err := s.conn.WriteTo(wire, dst); err != nil {
			// A send error counts as a lost packet; a permission problem ends the round.
			if isPermission(err) {
				return Result{}, ErrNoPermission
			}
			unsent, sendProblem = unsent+1, err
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
	res := Result{Sent: opts.Count, RTTs: r.answers()}
	if unsent > 0 {
		res.Note = fmt.Sprintf("%d of %d packets could not be sent (%v). Check the route and the network interface of this server.", unsent, opts.Count, sendReason(sendProblem))
	}
	return res, nil
}
