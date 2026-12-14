package probe

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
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
	SetReadDeadline(t time.Time) error
	Close() error
}

type icmpProbe struct {
	// listen opens an ICMP socket. network is one of "udp4", "udp6", "ip4:icmp", "ip6:ipv6-icmp".
	listen func(network, address string) (packetConn, error)
}

// NewICMP returns the ping probe. It uses unprivileged datagram sockets where the system offers them
// (Linux, macOS) and raw sockets elsewhere.
func NewICMP() Probe {
	return &icmpProbe{listen: func(network, address string) (packetConn, error) {
		c, err := icmp.ListenPacket(network, address)
		if err != nil {
			return nil, err
		}
		return c, nil
	}}
}

// resolve turns a host name or literal address into the IP to ping, preferring the first answer of the resolver.
func resolve(ctx context.Context, host string) (net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return ip, nil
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

// Run sends opts.Count echo requests, one every opts.PacketInterval, and collects the answers that arrive
// within opts.Timeout of their request. Cancelling ctx ends the round early with ctx.Err().
func (p *icmpProbe) Run(ctx context.Context, address string, opts Options) (Result, error) {
	if opts.Count < 1 {
		return Result{}, apperr.New("invalid_options", "A round needs at least one packet.", "Set probe.icmp.count to 1 or more.")
	}
	ip, err := resolve(ctx, address)
	if err != nil {
		return Result{}, err
	}
	v6 := ip.To4() == nil
	conn, network, err := p.open(v6)
	if err != nil {
		return Result{}, err
	}
	defer conn.Close()

	var dst net.Addr = &net.IPAddr{IP: ip}
	if strings.HasPrefix(network, "udp") {
		dst = &net.UDPAddr{IP: ip}
	}
	proto, reqType, replyType := 1, icmp.Type(ipv4.ICMPTypeEcho), icmp.Type(ipv4.ICMPTypeEchoReply)
	if v6 {
		proto, reqType, replyType = 58, ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply
	}

	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Result{}, err
	}
	id := int(binary.BigEndian.Uint16(nonce[:2]))

	var (
		mu       sync.Mutex
		sentAt   = make(map[int]time.Time, opts.Count)
		answered = make(map[int]time.Duration, opts.Count)
		allIn    = make(chan struct{})
		readerWG sync.WaitGroup
	)

	// The reader collects replies until the connection is closed.
	readerWG.Add(1)
	go func() {
		defer readerWG.Done()
		buf := make([]byte, 1500)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
			n, _, err := conn.ReadFrom(buf)
			now := time.Now()
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					continue
				}
				return
			}
			msg, err := icmp.ParseMessage(proto, buf[:n])
			if err != nil || msg.Type != replyType {
				continue
			}
			echo, ok := msg.Body.(*icmp.Echo)
			if !ok || len(echo.Data) < len(nonce) || string(echo.Data[:len(nonce)]) != string(nonce[:]) {
				continue
			}
			mu.Lock()
			if t, sent := sentAt[echo.Seq]; sent {
				if _, dup := answered[echo.Seq]; !dup && now.Sub(t) <= opts.Timeout {
					answered[echo.Seq] = now.Sub(t)
					if len(answered) == opts.Count {
						close(allIn)
					}
				}
			}
			mu.Unlock()
		}
	}()
	stop := func() { conn.Close(); readerWG.Wait() }

	for seq := 0; seq < opts.Count; seq++ {
		wire, err := (&icmp.Message{Type: reqType, Code: 0, Body: &icmp.Echo{ID: id, Seq: seq, Data: nonce[:]}}).Marshal(nil)
		if err != nil {
			stop()
			return Result{}, err
		}
		mu.Lock()
		sentAt[seq] = time.Now()
		mu.Unlock()
		if _, err := conn.WriteTo(wire, dst); err != nil {
			// A send error counts as a lost packet; a permission problem ends the round.
			if isPermission(err) {
				stop()
				return Result{}, ErrNoPermission
			}
		}
		if seq < opts.Count-1 {
			select {
			case <-ctx.Done():
				stop()
				return Result{}, ctx.Err()
			case <-time.After(opts.PacketInterval):
			}
		}
	}

	select {
	case <-allIn:
	case <-time.After(opts.Timeout):
	case <-ctx.Done():
		stop()
		return Result{}, ctx.Err()
	}
	stop()

	mu.Lock()
	defer mu.Unlock()
	res := Result{Sent: opts.Count, RTTs: make([]time.Duration, 0, len(answered))}
	for _, rtt := range answered {
		res.RTTs = append(res.RTTs, rtt)
	}
	return res, nil
}
