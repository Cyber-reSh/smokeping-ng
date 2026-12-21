package probe

import (
	"context"
	"encoding/binary"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeNTP is an NTP server for the tests: it answers every request with the fields it is told to send.
type fakeNTP struct {
	stratum   byte
	leap      byte   // the leap indicator
	kiss      string // sends stratum 0 with this code
	mode      byte   // 0 means server (4)
	short     bool   // answers with fewer bytes than a packet
	wrongOrig bool   // copies a wrong origin time
	silent    bool   // never answers
	delay     time.Duration
	mu        sync.Mutex
	requests  [][]byte
}

func (f *fakeNTP) seen() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.requests...)
}

func (f *fakeNTP) start(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			req := append([]byte(nil), buf[:n]...)
			f.mu.Lock()
			f.requests = append(f.requests, req)
			f.mu.Unlock()
			if f.silent || n < ntpPacketSize {
				continue
			}
			time.Sleep(f.delay)
			resp := make([]byte, ntpPacketSize)
			mode := f.mode
			if mode == 0 {
				mode = ntpModeServer
			}
			resp[0] = f.leap<<6 | 4<<3 | mode
			resp[1] = f.stratum
			if f.kiss != "" {
				resp[1] = 0
				copy(resp[12:16], f.kiss)
			}
			copy(resp[24:32], req[40:48]) // the origin time is the transmit time of the request
			if f.wrongOrig {
				resp[31] ^= 0xff
			}
			binary.BigEndian.PutUint64(resp[32:], ntpTimestamp(time.Now()))
			binary.BigEndian.PutUint64(resp[40:], ntpTimestamp(time.Now()))
			if f.short {
				resp = resp[:20]
			}
			_, _ = pc.WriteTo(resp, addr)
		}
	}()
	return pc.LocalAddr().(*net.UDPAddr).Port
}

func ntpOpts(port int) Options {
	return Options{Count: 3, Timeout: time.Second, NTP: &NTPQuery{Port: port, MaxStratum: 15}}
}

func TestNTPMeasuresTheAnswerOfTheServer(t *testing.T) {
	f := &fakeNTP{stratum: 2, delay: 5 * time.Millisecond}
	res, err := NewNTP().Run(context.Background(), "127.0.0.1", ntpOpts(f.start(t)))
	if err != nil || res.Sent != 3 || len(res.RTTs) != 3 || res.Note != "" {
		t.Fatalf("result = %+v, err = %v, want three measurements", res, err)
	}
	for _, rtt := range res.RTTs {
		if rtt < 5*time.Millisecond {
			t.Errorf("rtt = %v, the server waited 5 ms", rtt)
		}
	}
	if _, ok := res.Stages[StageWork]; !ok {
		t.Errorf("stages = %v, want the wait for the answer as work", res.Stages)
	}
	req := f.seen()[0]
	if len(req) != ntpPacketSize || req[0] != 0x23 {
		t.Errorf("request = % x, want a client packet of version 4", req)
	}
	if binary.BigEndian.Uint64(req[40:]) == 0 {
		t.Error("the request carries no transmit time")
	}
}

func TestNTPEveryRequestCarriesItsOwnTransmitTime(t *testing.T) {
	f := &fakeNTP{stratum: 1}
	NewNTP().Run(context.Background(), "127.0.0.1", ntpOpts(f.start(t)))
	seen := map[uint64]bool{}
	for _, r := range f.seen() {
		seen[binary.BigEndian.Uint64(r[40:])] = true
	}
	if len(seen) != 3 {
		t.Errorf("%d different transmit times in 3 requests", len(seen))
	}
}

func TestNTPNamesWhatIsWrongWithAnAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		server *fakeNTP
		max    int
		want   string
	}{
		"not synchronised (stratum 16)": {&fakeNTP{stratum: 16}, 15, "not synchronised"},
		"leap alarm":                    {&fakeNTP{stratum: 3, leap: 3}, 15, "not synchronised"},
		"above the highest stratum":     {&fakeNTP{stratum: 5}, 3, "stratum 5, above the highest stratum of the check (3)"},
		"short answer":                  {&fakeNTP{stratum: 2, short: true}, 15, "has 20 bytes"},
		"mode of a client":              {&fakeNTP{stratum: 2, mode: 3}, 15, "mode 3"},
		"answer for another request":    {&fakeNTP{stratum: 2, wrongOrig: true}, 15, "does not belong to the request"},
	} {
		t.Run(name, func(t *testing.T) {
			o := ntpOpts(c.server.start(t))
			o.NTP.MaxStratum = c.max
			res, err := NewNTP().Run(context.Background(), "127.0.0.1", o)
			if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, c.want) {
				t.Fatalf("result = %+v, err = %v, want no measurement and a note with %q", res, err, c.want)
			}
			if res.Sent != 3 {
				t.Errorf("sent = %d, a lost answer does not end the round", res.Sent)
			}
		})
	}
}

func TestNTPAcceptsEveryStratumUpToTheLimit(t *testing.T) {
	f := &fakeNTP{stratum: 5}
	o := ntpOpts(f.start(t))
	for _, max := range []int{5, 6, 15} {
		o.NTP.MaxStratum = max
		if res, err := NewNTP().Run(context.Background(), "127.0.0.1", o); err != nil || len(res.RTTs) != 3 {
			t.Errorf("max stratum %d: %+v, %v", max, res, err)
		}
	}
}

func TestNTPKissCodesEndTheRound(t *testing.T) {
	for code, want := range map[string]string{
		"RATE": "slow down",
		"DENY": "refuses this machine",
		"RSTR": "refuses this machine",
		"INIT": "kiss code (INIT)",
	} {
		t.Run(code, func(t *testing.T) {
			f := &fakeNTP{kiss: code}
			res, err := NewNTP().Run(context.Background(), "127.0.0.1", ntpOpts(f.start(t)))
			if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, want) {
				t.Fatalf("result = %+v, err = %v, want the note %q", res, err, want)
			}
			if res.Sent != 1 || len(f.seen()) != 1 {
				t.Errorf("sent = %d with %d requests, a server that says stay away is not asked again", res.Sent, len(f.seen()))
			}
		})
	}
}

func TestNTPNoAnswerAndNoServerAreLost(t *testing.T) {
	f := &fakeNTP{silent: true}
	o := ntpOpts(f.start(t))
	o.Count, o.Timeout = 1, 200*time.Millisecond
	res, err := NewNTP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "No answer within") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	pc, _ := net.ListenPacket("udp", "127.0.0.1:0")
	port := pc.LocalAddr().(*net.UDPAddr).Port
	pc.Close()
	o = ntpOpts(port)
	o.Count = 1
	res, err = NewNTP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || res.Note == "" {
		t.Fatalf("result = %+v, err = %v, want a lost round with a note", res, err)
	}
}

func TestNTPSetupIsChecked(t *testing.T) {
	for name, o := range map[string]Options{
		"no query":       {Count: 1, Timeout: time.Second},
		"no port":        {Count: 1, Timeout: time.Second, NTP: &NTPQuery{MaxStratum: 15}},
		"stratum zero":   {Count: 1, Timeout: time.Second, NTP: &NTPQuery{Port: 123}},
		"stratum 16":     {Count: 1, Timeout: time.Second, NTP: &NTPQuery{Port: 123, MaxStratum: 16}},
		"source address": {Count: 1, Timeout: time.Second, SourceAddress: "nonsense", NTP: &NTPQuery{Port: 123, MaxStratum: 15}},
	} {
		if _, err := NewNTP().Run(context.Background(), "127.0.0.1", o); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
