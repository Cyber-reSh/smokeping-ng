package probe

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// NTPQuery describes what an NTP check asks.
type NTPQuery struct {
	Port int
	// MaxStratum is the highest stratum of a server the check accepts, 1 to 15. Stratum 16 means the server has no
	// time source and always counts as lost.
	MaxStratum int
}

// The numbers of the protocol (RFC 5905): they are part of the format.
const (
	ntpPacketSize    = 48
	ntpClientHeader  = 0x23 // no leap warning, version 4, mode 3 (client)
	ntpModeServer    = 4
	ntpLeapAlarm     = 3
	ntpUnsynchronous = 16
	ntpEpochOffset   = 2208988800 // the seconds from 1900 (NTP) to 1970 (Unix)
)

type ntpProbe struct{}

// NewNTP returns the probe of NTP checks. Every attempt sends one request of the protocol (mode 3, version 4) and
// waits for the answer of the server; the time runs from the request to the answer. A server that is not
// synchronised, a stratum above the limit and a kiss code (a server that asks clients to stay away or to slow down)
// count as lost with the reason.
func NewNTP() Probe { return ntpProbe{} }

// Run implements Probe.
func (ntpProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	q := o.NTP
	if q == nil {
		return Result{}, apperr.New("no_ntp_check", "The NTP check has nothing to run.", "Open the check and save it again.")
	}
	if q.Port < 1 || q.Port > 65535 {
		return Result{}, invalidPortError("NTP")
	}
	if q.MaxStratum < 1 || q.MaxStratum >= ntpUnsynchronous {
		return Result{}, apperr.New("invalid_setting", "The NTP check has no valid highest stratum.", "Use a number from 1 to 15.")
	}
	if err := CheckSourceAddress(o.SourceAddress); err != nil {
		return Result{}, err
	}
	d, err := GuardedDialer(o.Guard, o.IPVersion, o.SourceAddress, o.Timeout)
	if err != nil {
		return Result{}, err
	}
	d.LocalAddr = udpAddr(d.LocalAddr)
	res := Result{Sent: o.Count}
	var seen []Timings
	for i := 0; i < o.Count; i++ {
		if i > 0 {
			if err := sleep(ctx, o.PacketInterval); err != nil {
				return Result{}, err
			}
		}
		a, kiss := ntpAttempt(ctx, d, address, o)
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		switch {
		case a.dialErr != nil && i == 0 && isUnresolvable(a.dialErr):
			return Result{}, ErrHostUnresolvable
		case kiss:
			// A server that asks clients to stay away or to slow down is not asked again in this round.
			res.Sent, res.Note = i+1, a.note
			res.Stages = stageMedians(seen)
			return res, nil
		case a.note != "":
			res.Note = a.note
		default:
			seen = append(seen, a.stages)
			res.RTTs = append(res.RTTs, a.took)
		}
	}
	res.Stages = stageMedians(seen)
	return res, nil
}

// ntpTimestamp is the time in the form of the protocol: seconds since 1900 and a fraction of a second.
func ntpTimestamp(t time.Time) uint64 {
	secs := uint64(t.Unix() + ntpEpochOffset)
	frac := uint64(t.Nanosecond()) << 32 / 1e9
	return secs<<32 | frac
}

func ntpAttempt(ctx context.Context, d *net.Dialer, address string, o Options) (a attempt, kiss bool) {
	q := o.NTP
	rec := newRecorder()
	start := time.Now()
	deadline := start.Add(o.Timeout)
	dctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	conn, err := dialTimed(dctx, d, "udp"+networkSuffix(o.IPVersion), net.JoinHostPort(address, strconv.Itoa(q.Port)), rec)
	if err != nil {
		return attempt{dialErr: err, note: describeDialError(err, q.Port, o.Timeout)}, false
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()
	_ = conn.SetDeadline(deadline)

	req := make([]byte, ntpPacketSize)
	req[0] = ntpClientHeader
	// The transmit time of the request comes back as the origin time of the answer. It carries a random part, so that
	// an answer that was not made for this request is recognised.
	var salt [4]byte
	_, _ = rand.Read(salt[:])
	sent := ntpTimestamp(time.Now())&^0xffffffff | uint64(binary.BigEndian.Uint32(salt[:]))
	binary.BigEndian.PutUint64(req[40:], sent)

	last := time.Now()
	if _, err := conn.Write(req); err != nil {
		a.note = describeStepError(err, "request", o.Timeout, "")
		return a, false
	}
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	if err != nil {
		if isRefused(err) {
			a.note = fmt.Sprintf("Nothing listens on UDP port %d: the machine answered with a refusal.", q.Port)
			return a, false
		}
		a.note = describeStepError(err, "answer", o.Timeout, "")
		return a, false
	}
	rec.add(StageWork, time.Since(last))
	took := time.Since(start)
	buf = buf[:n]

	if note, isKiss := checkNTPAnswer(buf, sent, q.MaxStratum); note != "" {
		a.note = note
		return a, isKiss
	}
	rec.rest(StageConnect, took)
	a.stages = rec.timings()
	a.took = o.total(took, a.stages)
	return a, false
}

// checkNTPAnswer says what is wrong with the answer of a server; empty when it is a good answer. The second result
// is true for a kiss code.
func checkNTPAnswer(b []byte, sent uint64, maxStratum int) (string, bool) {
	if len(b) < ntpPacketSize {
		return fmt.Sprintf("The answer has %d bytes, an NTP answer has at least %d. Check the port of the check.", len(b), ntpPacketSize), false
	}
	if mode := b[0] & 7; mode != ntpModeServer {
		return fmt.Sprintf("The answer is of the mode %d, an NTP server answers with mode %d. Check the port of the check.", mode, ntpModeServer), false
	}
	if binary.BigEndian.Uint64(b[24:]) != sent {
		return "The answer does not belong to the request: its origin time differs from the time the check sent.", false
	}
	stratum := int(b[1])
	if stratum == 0 { // a kiss code: four letters in the place of the reference
		code := string(bytes.TrimRight(b[12:16], "\x00"))
		switch code {
		case "RATE":
			return "The server asks clients to slow down (kiss code RATE). Raise the step of the check or lower the number of requests per round.", true
		case "DENY", "RSTR":
			return fmt.Sprintf("The server refuses this machine (kiss code %s). Ask its operator to allow the address of this check.", code), true
		}
		return fmt.Sprintf("The server sent a kiss code (%s) instead of the time.", serverWords(code, "")), true
	}
	if b[0]>>6 == ntpLeapAlarm || stratum >= ntpUnsynchronous {
		return "The server is not synchronised to a time source (stratum 16). Its time is no use until it is.", false
	}
	if stratum > maxStratum {
		return fmt.Sprintf("The server is at stratum %d, above the highest stratum of the check (%d).", stratum, maxStratum), false
	}
	if binary.BigEndian.Uint64(b[40:]) == 0 {
		return "The server answered without a time.", false
	}
	return "", false
}
