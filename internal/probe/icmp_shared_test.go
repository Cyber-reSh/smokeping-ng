package probe

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

// roundFilterConn answers like echoConn but drops every request whose round number (the second half of
// the payload) is even, which makes a misrouted answer visible.
type roundFilterConn struct{ *echoConn }

func (c roundFilterConn) WriteTo(b []byte, dst net.Addr) (int, error) {
	msg, err := icmp.ParseMessage(1, b)
	if err != nil {
		return 0, err
	}
	echo := msg.Body.(*icmp.Echo)
	if binary.BigEndian.Uint64(echo.Data[8:16])%2 == 0 {
		return len(b), nil
	}
	return c.echoConn.WriteTo(b, dst)
}

func TestRoundsShareOneSocketAndKeepTheirOwnAnswers(t *testing.T) {
	var opened atomic.Int32
	conn := roundFilterConn{newEchoConn(nil)}
	p := &icmpProbe{listen: func(string, string) (packetConn, error) { opened.Add(1); return conn, nil }}
	t.Cleanup(func() { p.Close() })

	const rounds = 40
	var wg sync.WaitGroup
	var full, empty, other atomic.Int32
	for i := 0; i < rounds; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := p.Run(context.Background(), "127.0.0.1", fastOpts(6))
			switch {
			case err != nil:
				other.Add(1)
			case len(res.RTTs) == 6:
				full.Add(1)
			case len(res.RTTs) == 0:
				empty.Add(1)
			default:
				other.Add(1)
			}
		}()
	}
	wg.Wait()
	if opened.Load() != 1 {
		t.Errorf("sockets opened = %d, want 1 for all rounds", opened.Load())
	}
	if full.Load() != rounds/2 || empty.Load() != rounds/2 || other.Load() != 0 {
		t.Errorf("full=%d empty=%d other=%d, want %d full rounds, %d empty rounds and none mixed up",
			full.Load(), empty.Load(), other.Load(), rounds/2, rounds/2)
	}
}

func TestAnswersWithoutOurNonceAreIgnored(t *testing.T) {
	conn := newEchoConn(func(int) bool { return true }) // the real requests are never answered
	p := probeWith(conn)
	t.Cleanup(func() { p.Close() })

	type outcome struct {
		res Result
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, err := p.Run(context.Background(), "127.0.0.1", Options{Count: 3, PacketInterval: 5 * time.Millisecond, Timeout: 200 * time.Millisecond})
		done <- outcome{res, err}
	}()

	// A foreign program's answer that looks right except for the nonce, aimed at round 1.
	data := make([]byte, 16)
	copy(data, "notours!")
	binary.BigEndian.PutUint64(data[8:], 1)
	forged, _ := (&icmp.Message{Type: ipv4.ICMPTypeEchoReply, Body: &icmp.Echo{ID: 1, Seq: 0, Data: data}}).Marshal(nil)
	for i := 0; i < 10; i++ {
		conn.replies <- forged
		time.Sleep(5 * time.Millisecond)
	}
	got := <-done
	if got.err != nil || len(got.res.RTTs) != 0 {
		t.Fatalf("answers = %d, err = %v; a reply without our nonce must not count", len(got.res.RTTs), got.err)
	}
}

func TestFailedSocketIsReplacedByTheNextRound(t *testing.T) {
	var mu sync.Mutex
	var conns []*echoConn
	p := &icmpProbe{listen: func(string, string) (packetConn, error) {
		mu.Lock()
		defer mu.Unlock()
		c := newEchoConn(nil)
		conns = append(conns, c)
		return c, nil
	}}
	t.Cleanup(func() { p.Close() })

	if res, err := p.Run(context.Background(), "127.0.0.1", fastOpts(2)); err != nil || len(res.RTTs) != 2 {
		t.Fatalf("first round: %v, %d answers", err, len(res.RTTs))
	}
	close(conns[0].fail)
	deadline := time.Now().Add(2 * time.Second)
	for {
		p.mu.Lock()
		gone := len(p.sockets) == 0
		p.mu.Unlock()
		if gone {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the failed socket was not dropped")
		}
		time.Sleep(time.Millisecond)
	}
	if res, err := p.Run(context.Background(), "127.0.0.1", fastOpts(2)); err != nil || len(res.RTTs) != 2 {
		t.Fatalf("round after the failure: %v, %d answers", err, len(res.RTTs))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(conns) != 2 {
		t.Errorf("sockets opened = %d, want 2 (one replacement)", len(conns))
	}
}

func TestClosedProbeRefusesRoundsWithReadableError(t *testing.T) {
	p := probeWith(newEchoConn(nil))
	if _, err := p.Run(context.Background(), "127.0.0.1", fastOpts(1)); err != nil {
		t.Fatal(err)
	}
	p.Close()
	_, err := p.Run(context.Background(), "127.0.0.1", fastOpts(1))
	if err == nil || !strings.Contains(err.Error(), "shut down") {
		t.Fatalf("err = %v, want a message that the probe has been shut down", err)
	}
}

// sizedConn records the receive buffer the probe asks for.
type sizedConn struct {
	*echoConn
	asked atomic.Int64
}

func (c *sizedConn) SetReadBuffer(n int) error { c.asked.Store(int64(n)); return nil }

func TestReceiveBufferFollowsTheOption(t *testing.T) {
	for _, want := range []int{0, 123456} {
		conn := &sizedConn{echoConn: newEchoConn(nil)}
		p := probeWith(conn)
		opts := fastOpts(1)
		opts.ReceiveBufferBytes = want
		if _, err := p.Run(context.Background(), "127.0.0.1", opts); err != nil {
			t.Fatal(err)
		}
		p.Close()
		if got := conn.asked.Load(); got != int64(want) {
			t.Errorf("receive buffer asked = %d, want %d", got, want)
		}
	}
}

func TestNamesCacheKeepsAnswersForTheTimeToLive(t *testing.T) {
	var c namesCache
	t0 := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	ip := net.ParseIP("192.0.2.7")
	c.put("a.example", ip, 90*time.Second, t0)
	if got, ok := c.get("a.example", t0.Add(89*time.Second)); !ok || !got.Equal(ip) {
		t.Errorf("before the time to live: %v, %v", got, ok)
	}
	if _, ok := c.get("a.example", t0.Add(91*time.Second)); ok {
		t.Error("after the time to live the answer must be asked for again")
	}
	if _, ok := c.get("b.example", t0); ok {
		t.Error("an unknown name is not cached")
	}
}

func TestNamesCacheDropsExpiredNames(t *testing.T) {
	var c namesCache
	t0 := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	ip := net.ParseIP("192.0.2.7")
	for _, h := range []string{"a", "b", "c"} {
		c.put(h, ip, 45*time.Second, t0)
	}
	c.put("d", ip, 45*time.Second, t0.Add(2*time.Minute))
	if len(c.entries) != 1 {
		t.Errorf("entries = %d, want only the fresh one after the old names expired", len(c.entries))
	}
}

func TestLiteralAddressesBypassTheCache(t *testing.T) {
	p := &icmpProbe{}
	ip, err := p.resolve(context.Background(), "192.0.2.9", 0, time.Hour)
	if err != nil || !ip.Equal(net.ParseIP("192.0.2.9")) || len(p.names.entries) != 0 {
		t.Errorf("ip=%v err=%v cached=%d, want the literal address and no cache entry", ip, err, len(p.names.entries))
	}
}

func TestUnresolvableNameIsNotCached(t *testing.T) {
	p := &icmpProbe{}
	if _, err := p.resolve(context.Background(), "no-such-host.invalid", 0, time.Hour); !errors.Is(err, ErrHostUnresolvable) && err == nil {
		t.Fatal("expected an error")
	}
	if len(p.names.entries) != 0 {
		t.Error("a failed lookup must not be cached")
	}
}

// sizeConn records the size of the packets it is asked to send, then answers like echoConn.
type sizeConn struct {
	*echoConn
	mu    sync.Mutex
	sizes []int
}

func (c *sizeConn) WriteTo(b []byte, dst net.Addr) (int, error) {
	if msg, err := icmp.ParseMessage(1, b); err == nil {
		c.mu.Lock()
		c.sizes = append(c.sizes, len(msg.Body.(*icmp.Echo).Data))
		c.mu.Unlock()
	}
	return c.echoConn.WriteTo(b, dst)
}

func TestPacketSizeIsTheNumberOfDataBytes(t *testing.T) {
	for _, tc := range []struct{ asked, want int }{{0, 16}, {10, 16}, {56, 56}, {1400, 1400}} {
		conn := &sizeConn{echoConn: newEchoConn(nil)}
		p := &icmpProbe{listen: func(string, string) (packetConn, error) { return conn, nil }}
		opts := fastOpts(2)
		opts.PacketSize = tc.asked
		res, err := p.Run(context.Background(), "127.0.0.1", opts)
		p.Close()
		if err != nil || len(res.RTTs) != 2 {
			t.Fatalf("size %d: %v, %d answers", tc.asked, err, len(res.RTTs))
		}
		for _, got := range conn.sizes {
			if got != tc.want {
				t.Errorf("asked %d bytes: packet carries %d data bytes, want %d", tc.asked, got, tc.want)
			}
		}
	}
}

func TestEachSourceAddressGetsItsOwnSocketBoundToIt(t *testing.T) {
	var mu sync.Mutex
	var bound []string
	p := &icmpProbe{listen: func(network, address string) (packetConn, error) {
		mu.Lock()
		bound = append(bound, address)
		mu.Unlock()
		return newEchoConn(nil), nil
	}}
	t.Cleanup(func() { p.Close() })
	for _, src := range []string{"", "127.0.0.2", "127.0.0.2", "127.0.0.3"} {
		opts := fastOpts(1)
		opts.SourceAddress = src
		if _, err := p.Run(context.Background(), "127.0.0.1", opts); err != nil {
			t.Fatalf("source %q: %v", src, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bound) != 3 || bound[0] != "0.0.0.0" || bound[1] != "127.0.0.2" || bound[2] != "127.0.0.3" {
		t.Errorf("sockets bound to %v, want 0.0.0.0, 127.0.0.2 and 127.0.0.3 once each", bound)
	}
}

func TestAnUnusableSourceAddressSaysSo(t *testing.T) {
	p := &icmpProbe{listen: func(string, string) (packetConn, error) {
		return nil, errors.New("bind: cannot assign requested address")
	}}
	opts := fastOpts(1)
	opts.SourceAddress = "192.0.2.99"
	_, err := p.Run(context.Background(), "127.0.0.1", opts)
	if err == nil || !strings.Contains(err.Error(), "192.0.2.99") || !strings.Contains(err.Error(), "assigned to a network interface") {
		t.Fatalf("error = %v", err)
	}
}
