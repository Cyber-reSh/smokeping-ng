package importer

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/rrd"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// The sample was written by RRDtool with the sources of SmokePing: uptime, loss, median and ping1 to ping5, a step
// of 300 seconds and AVERAGE, MAX and MIN archives of 1 and 6 steps. The updates start at 1765000200 and come
// every 300 seconds; every 7th round loses one packet, rounds 20 to 22 lose all five and round 30 has no loss value
// and no answer at all.
const sampleStart = 1765000200

func sampleFile(t *testing.T) *rrd.File {
	t.Helper()
	f, err := rrd.Open("../rrd/testdata/smokeping-sample.rrd")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func defaultRRD() RRDOptions {
	return RRDOptions{Function: "AVERAGE", PingPrefix: "ping", LossSource: "loss", MedianSource: "median"}
}

func levelOf(d RRDData, bucket int) *RRDLevel {
	for i := range d.Levels {
		if d.Levels[i].BucketSeconds == bucket {
			return &d.Levels[i]
		}
	}
	return nil
}

func pointAt(l *RRDLevel, unix int64) *store.Point {
	for i := range l.Points {
		if l.Points[i].At.Unix() == unix {
			return &l.Points[i]
		}
	}
	return nil
}

func TestConvertRRDTurnsRowsIntoCondensedPoints(t *testing.T) {
	d, err := ConvertRRD(sampleFile(t), defaultRRD())
	if err != nil {
		t.Fatal(err)
	}
	if d.Pings != 5 {
		t.Errorf("pings = %d, want 5", d.Pings)
	}
	fine := levelOf(d, 300)
	if fine == nil {
		t.Fatalf("no level of 300 seconds: %+v", d.Levels)
	}
	// Round 16 lost nothing: five answers, in milliseconds, ascending.
	p := pointAt(fine, sampleStart+300*16)
	if p == nil || p.Sent != 5 || p.Loss != 0 || len(p.Ranks) != 5 {
		t.Fatalf("round 16 = %+v", p)
	}
	if math.Abs(p.Ranks[0]-12.54) > 1e-6 || p.Ranks[0] > p.Ranks[4] {
		t.Errorf("ranks of round 16 = %v, want the first to be 12.54 ms and the list ascending", p.Ranks)
	}
	if p.Median == nil || math.Abs(*p.Median-13.2) > 1e-6 {
		t.Errorf("median of round 16 = %v, want the median of the file, 13.2 ms", p.Median)
	}
	// Round 28 lost one packet of five.
	if p := pointAt(fine, sampleStart+300*28); p == nil || math.Abs(p.Loss-0.2) > 1e-9 || len(p.Ranks) != 4 {
		t.Errorf("round 28 = %+v, want a loss of 0.2 and four answers", p)
	}
	// Round 21 lost everything: a point with full loss and nothing else.
	if p := pointAt(fine, sampleStart+300*21); p == nil || p.Loss != 1 || len(p.Ranks) != 0 || p.Median != nil {
		t.Errorf("round 21 = %+v, want a loss of 1 without answers", p)
	}
	// Round 30 holds nothing: SmokePing did not run, so there is no point.
	if p := pointAt(fine, sampleStart+300*30); p != nil {
		t.Errorf("round 30 became a point: %+v", p)
	}
	if len(fine.Points) != 23 {
		t.Errorf("%d points in the fine level, want 23 (24 rows, one empty)", len(fine.Points))
	}

	coarse := levelOf(d, 1800)
	if coarse == nil || len(coarse.Points) == 0 {
		t.Fatalf("no level of 1800 seconds: %+v", d.Levels)
	}
	for _, p := range coarse.Points {
		if p.At.Unix()%1800 != 0 || p.Sent != 30 {
			t.Errorf("coarse point at %d with %d packets, want a start on a 1800 second boundary and 30 packets (5 pings x 6 rounds)", p.At.Unix(), p.Sent)
		}
	}
}

func TestConvertRRDUsesTheNamesFromTheSettings(t *testing.T) {
	f := sampleFile(t)
	o := defaultRRD()
	o.PingPrefix = "echo"
	_, err := ConvertRRD(f, o)
	if err == nil || !strings.Contains(err.Error(), `"echo"`) || !strings.Contains(err.Error(), "import.rrd_ping_prefix") {
		t.Errorf("a prefix that matches nothing needs a message that names the setting, got %v", err)
	}

	o = defaultRRD()
	o.Function = "MAX"
	d, err := ConvertRRD(f, o)
	if err != nil || levelOf(d, 300) != nil || levelOf(d, 1800) == nil {
		t.Fatalf("the file has MAX archives only for 6 rounds: %v %+v", err, d)
	}
	avg, _ := ConvertRRD(f, defaultRRD())
	at := levelOf(d, 1800).Points[1].At.Unix()
	if a, m := pointAt(levelOf(avg, 1800), at), pointAt(levelOf(d, 1800), at); a == nil || m == nil || m.Ranks[len(m.Ranks)-1] < a.Ranks[len(a.Ranks)-1] {
		t.Errorf("the maximum of a bucket is not below its mean: %v %v", a, m)
	}

	o = defaultRRD()
	o.Function = "LAST" // the file has no such archive
	if _, err := ConvertRRD(f, o); err == nil || !strings.Contains(err.Error(), "LAST") {
		t.Errorf("an archive kind the file lacks needs a message, got %v", err)
	}

	o = defaultRRD()
	o.LossSource, o.MedianSource = "", ""
	d, err = ConvertRRD(f, o)
	if err != nil {
		t.Fatal(err)
	}
	fine := levelOf(d, 300)
	// Without a loss source the loss follows from the missing answers; the median comes from the answers (13.2 ms is
	// the file's value, the third of five answers is 0.0132*1.05 = 13.86 ms).
	if p := pointAt(fine, sampleStart+300*28); p == nil || math.Abs(p.Loss-0.2) > 1e-9 {
		t.Errorf("derived loss = %+v, want 0.2", p)
	}
	if p := pointAt(fine, sampleStart+300*16); p == nil || p.Median == nil || math.Abs(*p.Median-13.86) > 1e-6 {
		t.Errorf("derived median = %+v, want 13.86", p)
	}
}

func TestWindowKeepsOwnMeasurementsAndRetention(t *testing.T) {
	d, err := ConvertRRD(sampleFile(t), defaultRRD())
	if err != nil {
		t.Fatal(err)
	}
	all := func(w RRDData) int {
		n := 0
		for _, l := range w.Levels {
			n += len(l.Points)
		}
		return n
	}
	now := time.Unix(sampleStart+300*45, 0)
	if got, want := all(d.Window(time.Time{}, now, nil)), all(d); got != want {
		t.Errorf("without limits %d points are kept, want all %d", got, want)
	}
	// Own measurements start in the middle of round 25: every bucket that reaches past that moment is dropped.
	own := time.Unix(sampleStart+300*25+100, 0)
	w := d.Window(own, now, nil)
	for _, l := range w.Levels {
		for _, p := range l.Points {
			if end := p.At.Add(time.Duration(l.BucketSeconds) * time.Second); end.After(own) {
				t.Errorf("bucket %d starting %v reaches until %v, after the first own measurement %v", l.BucketSeconds, p.At, end, own)
			}
		}
	}
	if pointAt(levelOf(w, 300), sampleStart+300*24) == nil || pointAt(levelOf(w, 300), sampleStart+300*25) != nil {
		t.Errorf("round 24 ends before the own data and stays, round 25 reaches into it and goes")
	}
	// A level Smokeping-ng condenses itself keeps data only as long as its retention, as the housekeeping would delete more.
	levels := []store.Level{{BucketSeconds: 300, RetentionDays: 1}}
	w = d.Window(time.Time{}, now.Add(24*time.Hour), levels)
	if l := levelOf(w, 300); l != nil {
		t.Errorf("a day later the fine level is older than its retention of 1 day, got %d points", len(l.Points))
	}
	if levelOf(w, 1800) == nil {
		t.Errorf("the coarse level has no retention setting and stays")
	}
}

func hostTree() []store.Target {
	return []store.Target{
		{ID: 1, Kind: store.KindFolder, Name: "Customers"},
		{ID: 2, ParentID: 1, Kind: store.KindFolder, Name: "Berlin Office"},
		{ID: 3, ParentID: 2, Kind: store.KindHost, Name: "Router 1"},
		{ID: 4, ParentID: 2, Kind: store.KindHost, Name: "Switch"},
		{ID: 5, ParentID: 1, Kind: store.KindFolder, Name: "Hamburg"},
		{ID: 6, ParentID: 5, Kind: store.KindHost, Name: "Switch"},
		{ID: 7, Kind: store.KindHost, Name: "Internet"},
	}
}

func TestMatchRRDPath(t *testing.T) {
	cases := []struct {
		path string
		want int64 // 0 = no single host
	}{
		{"Customers/Berlin_Office/Router_1.rrd", 3},
		{"customers/berlin office/router-1.RRD", 3},
		{`Customers\Hamburg\Switch.rrd`, 6},
		{"smokeping/Customers/Berlin_Office/Switch.rrd", 4}, // the data folder itself is not part of the tree
		{"Berlin_Office/Router_1.rrd", 3},                   // a sub folder of the data folder
		{"Router_1.rrd", 3},                                 // the name alone is clear
		{"Internet.rrd", 7},
		{"Switch.rrd", 0},                          // two hosts of that name
		{"Customers/Berlin_Office/Printer.rrd", 0}, // no such host
		{"Customers/Berlin_Office.rrd", 0},         // a folder is no host
		{"Customers/Hamburg/Router_1.rrd", 0},      // the name exists, in another folder
		{"", 0},
	}
	for _, c := range cases {
		host, ok := MatchRRDPath(c.path, hostTree())
		if c.want == 0 && ok || c.want != 0 && (!ok || host.ID != c.want) {
			t.Errorf("%q matched %d (%v), want %d", c.path, host.ID, ok, c.want)
		}
	}
}
