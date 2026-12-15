package probe

import (
	"context"
	"net"
	"strconv"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

type tcpProbe struct{}

// NewTCP returns the probe of TCP checks. A round opens Count connections one after the other; the time of a
// connection is the time until it is made, name lookup included, and it is closed at once. A connection that is
// refused, times out or is held back by the guard counts as lost, with the reason in Result.Note.
func NewTCP() Probe { return tcpProbe{} }

// Run implements Probe.
func (tcpProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if o.Port < 1 || o.Port > 65535 {
		return Result{}, apperr.New("invalid_port", "The TCP check has no valid port.", "Use a port from 1 to 65535.")
	}
	if err := checkSourceAddress(o.SourceAddress); err != nil {
		return Result{}, err
	}
	d, err := GuardedDialer(o.Guard, o.IPVersion, o.SourceAddress, o.Timeout)
	if err != nil {
		return Result{}, err
	}
	target := net.JoinHostPort(address, strconv.Itoa(o.Port))
	res := Result{Sent: o.Count}
	for i := 0; i < o.Count; i++ {
		if i > 0 {
			if err := sleep(ctx, o.PacketInterval); err != nil {
				return Result{}, err
			}
		}
		start := time.Now()
		conn, err := d.DialContext(ctx, Network(o.IPVersion), target)
		took := time.Since(start)
		if err == nil {
			conn.Close()
			res.RTTs = append(res.RTTs, took)
			continue
		}
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if i == 0 && isUnresolvable(err) {
			return Result{}, ErrHostUnresolvable
		}
		res.Note = describeDialError(err, o.Port, o.Timeout)
	}
	return res, nil
}
