package probe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

func TestNetworkGuardAllowsEverythingWithoutNetworks(t *testing.T) {
	g, err := NetworkGuard(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := g(netip.MustParseAddr("203.0.113.9")); err != nil {
		t.Errorf("an empty list must allow every address: %v", err)
	}
}

func TestNetworkGuardRefusesOutsideTheList(t *testing.T) {
	g, err := NetworkGuard([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	if err := g(netip.MustParseAddr("10.1.2.3")); err != nil {
		t.Errorf("10.1.2.3 lies inside: %v", err)
	}
	err = g(netip.MustParseAddr("127.0.0.1"))
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "network_not_allowed" || !strings.Contains(ae.Message, "127.0.0.1") || !strings.Contains(ae.Hint, "target.allowed_networks") {
		t.Errorf("err = %v, want network_not_allowed naming the address and the setting", err)
	}
	// an IPv4-mapped IPv6 address counts as its IPv4 address
	if err := g(netip.MustParseAddr("::ffff:10.1.2.3")); err != nil {
		t.Errorf("a mapped address must be judged as IPv4: %v", err)
	}
}

func TestNetworkGuardRejectsABadNetwork(t *testing.T) {
	_, err := NetworkGuard([]string{"10.0.0.0"})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "invalid_setting" {
		t.Errorf("err = %v, want invalid_setting", err)
	}
}

func listener(t *testing.T) (net.Listener, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return ln, ln.Addr().String()
}

func TestGuardedDialerRefusesAForbiddenAddress(t *testing.T) {
	_, addr := listener(t)
	g, _ := NetworkGuard([]string{"10.0.0.0/8"})
	d, err := GuardedDialer(g, 0, "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.DialContext(context.Background(), "tcp", addr)
	if err == nil || !strings.Contains(err.Error(), "outside the networks") {
		t.Errorf("err = %v, want the refusal of the guard", err)
	}
}

func TestGuardedDialerAllowsAnAllowedAddress(t *testing.T) {
	_, addr := listener(t)
	g, _ := NetworkGuard([]string{"127.0.0.0/8"})
	d, _ := GuardedDialer(g, 0, "", time.Second)
	c, err := d.DialContext(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

func TestGuardedDialerUsesTheSourceAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		got <- c.RemoteAddr().(*net.TCPAddr).IP.String()
		c.Close()
	}()
	d, err := GuardedDialer(nil, 0, "127.0.0.1", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c, err := d.DialContext(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if ip := <-got; ip != "127.0.0.1" {
		t.Errorf("the peer saw %s, want 127.0.0.1", ip)
	}
}

func TestGuardedDialerRefusesABadSourceAddress(t *testing.T) {
	if _, err := GuardedDialer(nil, 0, "not-an-ip", time.Second); err == nil {
		t.Error("a source address that is no IP must be refused")
	}
}

func TestNetworkNamesFollowTheIPVersion(t *testing.T) {
	for v, want := range map[int]string{0: "tcp", 4: "tcp4", 6: "tcp6"} {
		if got := Network(v); got != want {
			t.Errorf("Network(%d) = %q, want %q", v, got, want)
		}
	}
}
