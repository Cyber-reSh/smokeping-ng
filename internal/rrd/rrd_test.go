package rrd

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The sample was written by RRDtool itself (version 1.10.2, 64-bit little endian) with the data sources and
// archives of a SmokePing file, only smaller: five pings and archives of a few rows. Its XML dump, made by
// rrdtool dump, holds the values the reader must reproduce.
const samplePath = "testdata/smokeping-sample.rrd"

type dumpedRow struct {
	end    int64
	values []float64
}

type dumpedArchive struct {
	function string
	pdp      int64
	rows     []dumpedRow
}

var (
	reRRA  = regexp.MustCompile(`(?s)<rra>(.*?)</rra>`)
	reCF   = regexp.MustCompile(`<cf>\s*(\w+)\s*</cf>`)
	rePDP  = regexp.MustCompile(`<pdp_per_row>\s*(\d+)\s*</pdp_per_row>`)
	reRow  = regexp.MustCompile(`<!-- [^/]*/ (\d+) --> <row>((?:<v>[^<]*</v>)+)</row>`)
	reCell = regexp.MustCompile(`<v>\s*([^<\s]*)\s*</v>`)
)

func dumpOf(t *testing.T) []dumpedArchive {
	t.Helper()
	raw, err := os.ReadFile("testdata/smokeping-sample.xml")
	if err != nil {
		t.Fatal(err)
	}
	var out []dumpedArchive
	for _, m := range reRRA.FindAllStringSubmatch(string(raw), -1) {
		a := dumpedArchive{function: reCF.FindStringSubmatch(m[1])[1]}
		a.pdp, _ = strconv.ParseInt(rePDP.FindStringSubmatch(m[1])[1], 10, 64)
		for _, r := range reRow.FindAllStringSubmatch(m[1], -1) {
			end, _ := strconv.ParseInt(r[1], 10, 64)
			row := dumpedRow{end: end}
			for _, c := range reCell.FindAllStringSubmatch(r[2], -1) {
				v := math.NaN()
				if c[1] != "NaN" {
					v, _ = strconv.ParseFloat(c[1], 64)
				}
				row.values = append(row.values, v)
			}
			a.rows = append(a.rows, row)
		}
		out = append(out, a)
	}
	return out
}

func same(a, b float64) bool {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.IsNaN(a) && math.IsNaN(b)
	}
	return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b))
}

func TestReadMatchesTheDumpOfRRDtool(t *testing.T) {
	f, err := Open(samplePath)
	if err != nil {
		t.Fatal(err)
	}
	want := dumpOf(t)
	if f.Step != 300 || f.LastUpdate != 1765012200 {
		t.Errorf("step %d, last update %d, want 300 and 1765012200", f.Step, f.LastUpdate)
	}
	if got := strings.Join(f.Sources, ","); got != "uptime,loss,median,ping1,ping2,ping3,ping4,ping5" {
		t.Errorf("sources = %s", got)
	}
	if len(f.Archives) != len(want) || len(want) != 4 {
		t.Fatalf("%d archives, the dump has %d", len(f.Archives), len(want))
	}
	cells := 0
	for i, a := range f.Archives {
		w := want[i]
		if a.Function != w.function || a.PdpPerRow != w.pdp || len(a.Rows) != len(w.rows) {
			t.Fatalf("archive %d: %s/%d with %d rows, dump says %s/%d with %d rows", i, a.Function, a.PdpPerRow, len(a.Rows), w.function, w.pdp, len(w.rows))
		}
		for r, row := range a.Rows {
			if end := a.RowEnd(r, f.Step); end != w.rows[r].end {
				t.Fatalf("archive %d row %d ends at %d, the dump says %d", i, r, end, w.rows[r].end)
			}
			for d, v := range row {
				cells++
				if !same(v, w.rows[r].values[d]) {
					t.Fatalf("archive %d row %d source %s = %v, the dump says %v", i, r, f.Sources[d], v, w.rows[r].values[d])
				}
			}
		}
	}
	if cells < 400 {
		t.Errorf("only %d values compared", cells)
	}
}

func TestReadRefusesWhatIsNotAnRRDFile(t *testing.T) {
	cases := map[string][]byte{
		"empty":     {},
		"text":      []byte("this is a text file with more than enough bytes to look like a header, but it is not one"),
		"truncated": mustRead(t)[:300],
	}
	full := mustRead(t)
	cases["cut in the data"] = full[:len(full)-1000]
	cases["extra bytes"] = append(append([]byte{}, full...), 1, 2, 3)
	for name, b := range cases {
		if _, err := Read(bytes.NewReader(b), int64(len(b)), name+".rrd"); err == nil || !strings.Contains(err.Error(), name+".rrd") {
			t.Errorf("%s: error %v, want a message that names the file", name, err)
		}
	}
	_, err := Read(bytes.NewReader(cases["text"]), int64(len(cases["text"])), "x.rrd")
	if err == nil || !strings.Contains(err.Error(), "does not start with the marker") || !strings.Contains(err.Error(), "ending .rrd") {
		t.Errorf("a text file needs a readable reason: %v", err)
	}
}

func mustRead(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// convert rewrites the sample for another machine type: it moves every structure to the offsets of the layout
// and writes numbers in its byte order, so that the reader has to find the layout by itself.
func convert(t *testing.T, src []byte, to layout, live int) []byte {
	t.Helper()
	from := layout{binary.LittleEndian, 8, 8}
	fo, to2 := from.offsets(), to.offsets()
	dsCnt := int(binary.LittleEndian.Uint64(src[fo.dsCnt:]))
	rraCnt := int(binary.LittleEndian.Uint64(src[fo.rraCnt:]))
	step := binary.LittleEndian.Uint64(src[fo.pdpStep:])

	putU := func(b []byte, v uint64) {
		if to.ulong == 4 {
			to.order.PutUint32(b, uint32(v))
		} else {
			to.order.PutUint64(b, v)
		}
	}
	out := make([]byte, to2.headerSize)
	copy(out, src[:9])
	to.order.PutUint64(out[to2.floatCookie:], math.Float64bits(floatCookie))
	putU(out[to2.dsCnt:], uint64(dsCnt))
	putU(out[to2.rraCnt:], uint64(rraCnt))
	putU(out[to2.pdpStep:], step)

	pos := fo.headerSize
	for i := 0; i < dsCnt; i++ {
		d := make([]byte, to2.dsDefSize)
		copy(d, src[pos:pos+40])
		out = append(out, d...)
		pos += fo.dsDefSize
	}
	rows := make([]int, rraCnt)
	for i := 0; i < rraCnt; i++ {
		d := make([]byte, to2.rraDefSize)
		copy(d, src[pos:pos+20])
		rows[i] = int(binary.LittleEndian.Uint64(src[pos+fo.rraRows:]))
		putU(d[to2.rraRows:], uint64(rows[i]))
		putU(d[to2.rraPdp:], binary.LittleEndian.Uint64(src[pos+fo.rraPdp:]))
		out = append(out, d...)
		pos += fo.rraDefSize
	}
	liveBytes := make([]byte, live)
	last := binary.LittleEndian.Uint64(src[pos:])
	if live == 4 || live == 12 {
		to.order.PutUint32(liveBytes, uint32(last))
	} else {
		to.order.PutUint64(liveBytes, last)
	}
	out = append(out, liveBytes...)
	pos += 16
	out = append(out, make([]byte, dsCnt*to2.pdpPrepSize+rraCnt*dsCnt*to2.cdpPrepSize)...)
	pos += dsCnt*fo.pdpPrepSize + rraCnt*dsCnt*fo.cdpPrepSize
	for i := 0; i < rraCnt; i++ {
		p := make([]byte, to2.rraPtrSize)
		putU(p, binary.LittleEndian.Uint64(src[pos:]))
		out = append(out, p...)
		pos += fo.rraPtrSize
	}
	for _, n := range rows {
		for i := 0; i < n*dsCnt; i++ {
			v := math.Float64frombits(binary.LittleEndian.Uint64(src[pos:]))
			var b [8]byte
			to.order.PutUint64(b[:], math.Float64bits(v))
			out = append(out, b[:]...)
			pos += 8
		}
	}
	if pos != len(src) {
		t.Fatalf("converted %d of %d bytes", pos, len(src))
	}
	return out
}

func TestReadFindsTheLayoutOfOtherMachineTypes(t *testing.T) {
	src := mustRead(t)
	want, err := Read(bytes.NewReader(src), int64(len(src)), "sample")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		l    layout
		live int
	}{
		{"64-bit little endian, old header", layout{binary.LittleEndian, 8, 8}, 8},
		{"64-bit big endian", layout{binary.BigEndian, 8, 8}, 16},
		{"32-bit x86", layout{binary.LittleEndian, 4, 4}, 8},
		{"32-bit ARM", layout{binary.LittleEndian, 4, 8}, 16},
		{"32-bit big endian with 4 byte time", layout{binary.BigEndian, 4, 8}, 4},
	}
	for _, c := range cases {
		b := convert(t, src, c.l, c.live)
		got, err := Read(bytes.NewReader(b), int64(len(b)), c.name)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got.Step != want.Step || got.LastUpdate != want.LastUpdate || len(got.Archives) != len(want.Archives) {
			t.Errorf("%s: header differs: %+v", c.name, got)
			continue
		}
		for i := range got.Archives {
			if got.Archives[i].End != want.Archives[i].End {
				t.Errorf("%s: archive %d ends at %d, want %d", c.name, i, got.Archives[i].End, want.Archives[i].End)
			}
			for r := range got.Archives[i].Rows {
				for d := range got.Archives[i].Rows[r] {
					if !same(got.Archives[i].Rows[r][d], want.Archives[i].Rows[r][d]) {
						t.Fatalf("%s: archive %d row %d source %d differs", c.name, i, r, d)
					}
				}
			}
		}
	}
}

// A step and a number of steps per row whose product does not fit into 64 bits must not end in a division by zero.
func TestReadRefusesStepsThatOverflow(t *testing.T) {
	l := layout{binary.LittleEndian, 8, 8}
	o := l.offsets()
	for name, c := range map[string]struct{ step, pdp uint64 }{
		"product wraps to zero": {1 << 32, 1 << 32},
		"huge step":             {1 << 62, 4},
		"huge row":              {300, 1 << 62},
	} {
		b := mustRead(t)
		dsCnt := int(binary.LittleEndian.Uint64(b[o.dsCnt:]))
		binary.LittleEndian.PutUint64(b[o.pdpStep:], c.step)
		binary.LittleEndian.PutUint64(b[o.headerSize+dsCnt*o.dsDefSize+o.rraPdp:], c.pdp)
		_, err := Read(bytes.NewReader(b), int64(len(b)), name+".rrd")
		if err == nil || !strings.Contains(err.Error(), "numbers that make no sense") {
			t.Errorf("%s: error %v, want the file refused with the reason", name, err)
		}
	}
}
