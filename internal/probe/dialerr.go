package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"syscall"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// isUnresolvable reports whether the error says that a host name could not be turned into an address.
func isUnresolvable(err error) bool {
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr)
}

// CheckSourceAddress refuses a source address that does not belong to this machine. Such a round cannot be run at
// all, so the caller reports it as a problem of this machine (a gap in the graph), not as a lost round.
func CheckSourceAddress(source string) error {
	if source == "" {
		return nil
	}
	want, err := netip.ParseAddr(source)
	if err != nil {
		return apperr.New("invalid_setting", fmt.Sprintf("The source address %q is not an IP address.", source),
			"Enter an IPv4 or IPv6 address of this machine, or leave the field empty.")
	}
	if want.IsUnspecified() {
		return nil // 0.0.0.0 and :: bind to any interface
	}
	want = want.WithZone("").Unmap() // the list of interfaces knows no zones
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil // the interfaces cannot be listed; the dial itself will report a bad address
	}
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Unmap() == want {
			return nil
		}
	}
	return apperr.New("source_address_unusable", fmt.Sprintf("The source address %s does not belong to this machine.", source),
		"Clear the source address of the place, the check or the setting, or enter an address of this machine. A Docker container with bridge networking does not own the address of its host.")
}

// describeDialError says in words why a connection was not made.
func describeDialError(err error, port int, timeout time.Duration) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Message
	}
	var ne net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return fmt.Sprintf("No answer on port %d within %s.", port, seconds(timeout))
	case isRefused(err):
		return fmt.Sprintf("Connection refused on port %d.", port)
	}
	return fmt.Sprintf("The connection to port %d failed: %s.", port, strings.TrimSuffix(err.Error(), "."))
}

// wsaConnRefused is the error number Windows gives for a refused connection; the messages of that system follow its
// language, so the number is what can be relied on.
const wsaConnRefused = 10061

func isRefused(err error) bool {
	var errno syscall.Errno
	if errors.As(err, &errno) && errno == wsaConnRefused {
		return true
	}
	return errors.Is(err, syscall.ECONNREFUSED)
}

// seconds writes a duration as seconds, for example "2 s" or "0.2 s".
func seconds(d time.Duration) string {
	return fmt.Sprintf("%g s", d.Seconds())
}

// sleep waits for d or until the context ends; it returns the error of the context in that case.
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
