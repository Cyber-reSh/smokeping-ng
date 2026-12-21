package probe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// The protocols a socket check talks.
const (
	SocketTCP = "tcp"
	SocketUDP = "udp"
)

// SocketExchange describes what a socket check sends and what it waits for: a connection, optionally some bytes, and
// an answer that contains some bytes.
type SocketExchange struct {
	Protocol string // SocketTCP or SocketUDP
	Port     int
	// Send is the text sent after the connection, in the notation of ParseSocketText; empty sends nothing. A UDP
	// check needs it, because a UDP server answers only to a datagram.
	Send string
	// Expect is the text the answer must contain, in the notation of ParseSocketText; empty accepts any answer.
	// A TCP check with neither Send nor Expect measures the connection only.
	Expect string
	// MaxReadBytes is the most that is read of the answer while the text is looked for.
	MaxReadBytes int
}

// MaxSocketSend is the longest text a socket check sends: one datagram or a short request. It is a limit of the
// format.
const MaxSocketSend = 4096

// ParseSocketText turns the notation of a socket check into bytes. Text is taken as it is; a backslash starts an
// escape: \r, \n, \t, \\ and \xNN (two hexadecimal digits).
func ParseSocketText(text string) ([]byte, error) {
	var out []byte
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c != '\\' {
			out = append(out, c)
			continue
		}
		if i+1 >= len(text) {
			return nil, errors.New("the text ends with a lone backslash; write two for one backslash")
		}
		i++
		switch text[i] {
		case 'r':
			out = append(out, '\r')
		case 'n':
			out = append(out, '\n')
		case 't':
			out = append(out, '\t')
		case '\\':
			out = append(out, '\\')
		case 'x':
			if i+2 >= len(text) {
				return nil, errors.New(`\x needs two hexadecimal digits, for example \x0a`)
			}
			n, err := strconv.ParseUint(text[i+1:i+3], 16, 8)
			if err != nil {
				return nil, fmt.Errorf(`\x%s is not a byte; write two hexadecimal digits, for example \x0a`, text[i+1:i+3])
			}
			out = append(out, byte(n))
			i += 2
		default:
			return nil, fmt.Errorf(`\%c is not known; use \r, \n, \t, \\ or \xNN`, text[i])
		}
	}
	return out, nil
}

type socketProbe struct{}

// NewSocket returns the probe of socket checks. Every attempt opens a new connection (TCP) or sends a datagram
// (UDP), sends the text of the check and waits for an answer with the expected text. The time runs from the start to
// that answer.
func NewSocket() Probe { return socketProbe{} }

// Run implements Probe.
func (socketProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	x := o.Socket
	if x == nil {
		return Result{}, apperr.New("no_socket_check", "The socket check has nothing to run.", "Open the check and save it again.")
	}
	if x.Port < 1 || x.Port > 65535 {
		return Result{}, invalidPortError("socket")
	}
	if x.Protocol != SocketTCP && x.Protocol != SocketUDP {
		return Result{}, apperr.New("invalid_setting", "The socket check has no valid protocol.", "Choose tcp or udp in the check.")
	}
	send, err := ParseSocketText(x.Send)
	if err != nil {
		return Result{}, apperr.New("invalid_setting", "The text a socket check sends cannot be read: "+err.Error()+".", "Correct the text in the check.")
	}
	expect, err := ParseSocketText(x.Expect)
	if err != nil {
		return Result{}, apperr.New("invalid_setting", "The text a socket check expects cannot be read: "+err.Error()+".", "Correct the text in the check.")
	}
	if len(send) > MaxSocketSend {
		return Result{}, apperr.New("invalid_setting", fmt.Sprintf("The text a socket check sends is longer than %d bytes.", MaxSocketSend), "Shorten the text in the check.")
	}
	if x.Protocol == SocketUDP && len(send) == 0 {
		return Result{}, apperr.New("invalid_setting", "A UDP check needs a text to send, because a UDP server answers only to a datagram.", "Enter the text the check sends, or use a TCP check to test the port.")
	}
	if x.MaxReadBytes < 1 {
		return Result{}, apperr.New("invalid_setting", "The socket check reads no answer.", "Set probe.socket.max_read_kb to a positive number.")
	}
	if err := CheckSourceAddress(o.SourceAddress); err != nil {
		return Result{}, err
	}
	d, err := GuardedDialer(o.Guard, o.IPVersion, o.SourceAddress, o.Timeout)
	if err != nil {
		return Result{}, err
	}
	if x.Protocol == SocketUDP {
		d.LocalAddr = udpAddr(d.LocalAddr)
	}
	res := Result{Sent: o.Count}
	var seen []Timings
	for i := 0; i < o.Count; i++ {
		if i > 0 {
			if err := sleep(ctx, o.PacketInterval); err != nil {
				return Result{}, err
			}
		}
		a := socketAttempt(ctx, d, address, o, send, expect)
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		switch {
		case a.dialErr != nil && i == 0 && isUnresolvable(a.dialErr):
			return Result{}, ErrHostUnresolvable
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

// udpAddr turns the local address of a dialer into the form UDP needs.
func udpAddr(a net.Addr) net.Addr {
	if t, ok := a.(*net.TCPAddr); ok {
		return &net.UDPAddr{IP: t.IP, Port: t.Port, Zone: t.Zone}
	}
	return a
}

// socketAttempt makes one exchange.
func socketAttempt(ctx context.Context, d *net.Dialer, address string, o Options, send, expect []byte) attempt {
	x := o.Socket
	rec := newRecorder()
	start := time.Now()
	deadline := start.Add(o.Timeout)
	dctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	network := x.Protocol + networkSuffix(o.IPVersion)
	conn, err := dialTimed(dctx, d, network, net.JoinHostPort(address, strconv.Itoa(x.Port)), rec)
	if err != nil {
		return attempt{dialErr: err, note: describeDialError(err, x.Port, o.Timeout)}
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	last := time.Now()
	mark := func(stage string) {
		now := time.Now()
		rec.add(stage, now.Sub(last))
		last = now
	}
	var a attempt
	if len(send) == 0 && len(expect) == 0 { // the connection is the measurement
		return finishSocket(a, rec, start, o)
	}
	stage := StageGreeting // the server speaks first
	phase := "greeting"
	if len(send) > 0 {
		if _, err := conn.Write(send); err != nil {
			a.note = describeStepError(err, "sending", o.Timeout, "")
			return a
		}
		stage, phase = StageWork, "answer"
	}
	buf := make([]byte, 0, 512)
	chunk := make([]byte, 2048)
	for {
		n, err := conn.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if len(buf) > x.MaxReadBytes {
			buf = buf[:x.MaxReadBytes]
		}
		if n > 0 && (len(expect) == 0 || bytes.Contains(buf, expect)) {
			mark(stage)
			return finishSocket(a, rec, start, o)
		}
		if err != nil || len(buf) >= x.MaxReadBytes || x.Protocol == SocketUDP {
			if len(buf) > 0 && len(expect) > 0 {
				a.note = fmt.Sprintf("The answer does not contain the expected text. It starts with: %s", serverWords(printable(buf), ""))
				return a
			}
			if err == nil {
				err = errors.New("no answer")
			}
			if isRefused(err) {
				a.note = fmt.Sprintf("Nothing listens on port %d: the machine answered with a refusal.", x.Port)
				return a
			}
			a.note = describeStepError(err, phase, o.Timeout, "")
			return a
		}
	}
}

func networkSuffix(ipVersion int) string {
	switch ipVersion {
	case 4:
		return "4"
	case 6:
		return "6"
	}
	return ""
}

// printable shows the start of an answer as text, bytes that are no text as \xNN.
func printable(b []byte) string {
	if len(b) > maxNoteText {
		b = b[:maxNoteText]
	}
	var out []byte
	for _, c := range b {
		switch {
		case c >= ' ' && c < 0x7f:
			out = append(out, c)
		default:
			out = append(out, fmt.Sprintf(`\x%02x`, c)...)
		}
	}
	return string(out)
}

// finishSocket ends a successful attempt.
func finishSocket(a attempt, rec *recorder, start time.Time, o Options) attempt {
	took := time.Since(start)
	rec.rest(StageConnect, took)
	a.stages = rec.timings()
	a.took = o.total(took, a.stages)
	return a
}
