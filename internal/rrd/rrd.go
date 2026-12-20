// Package rrd reads the binary files of RRDtool, the format SmokePing stores its measurements in. Only reading
// is supported, and only what is needed to take over data: the data sources and the rows of every archive.
//
// The layout of an RRD file depends on the machine that wrote it (the size of C's unsigned long and the
// alignment of doubles). The reader tries the layouts of 64-bit and 32-bit machines in both byte orders and
// accepts the one whose computed size equals the size of the file.
package rrd

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/brightcolor/spng/internal/apperr"
)

// floatCookie is the number every RRD file carries to show the byte order and the format of its doubles.
const floatCookie = 8.642135e130

// Limits that keep a damaged file from asking for huge amounts of memory. A file that exceeds them is refused
// with a message.
const (
	maxDataSources = 2000
	maxArchives    = 2000
	// maxSteps bounds the step of a file and the steps per row, so that their product fits into 64 bits.
	maxSteps = 1 << 31
)

// File is the content of one RRD file.
type File struct {
	Step       int64    // seconds between two primary data points
	LastUpdate int64    // Unix time of the last update
	Sources    []string // names of the data sources, in file order
	Archives   []Archive
}

// Archive is one round robin archive: a consolidation function over PdpPerRow steps, kept for a number of rows.
type Archive struct {
	Function  string // AVERAGE, MIN, MAX or LAST
	PdpPerRow int64  // steps consolidated into one row
	Rows      [][]float64
	// End is the Unix time at the end of the newest row. The row before ends PdpPerRow*Step seconds earlier.
	End int64
}

// Resolution is the number of seconds one row covers.
func (a Archive) Resolution(step int64) int64 { return a.PdpPerRow * step }

// RowEnd is the Unix time at the end of row i (0 is the oldest).
func (a Archive) RowEnd(i int, step int64) int64 {
	return a.End - int64(len(a.Rows)-1-i)*a.Resolution(step)
}

// layout describes how the machine that wrote the file stores its numbers.
type layout struct {
	order  binary.ByteOrder
	ulong  int // size of C's unsigned long: 8 on 64-bit machines, 4 on 32-bit ones
	dalign int // alignment of a double: 8, or 4 on 32-bit x86
}

func (l layout) alignUp(n, a int) int { return (n + a - 1) / a * a }

// Offsets inside the structures, derived from the layout.
type offsets struct {
	floatCookie, dsCnt, rraCnt, pdpStep, headerSize int
	dsDefSize                                       int
	rraRows, rraPdp, rraDefSize                     int
	pdpPrepSize, cdpPrepSize, rraPtrSize            int
}

func (l layout) offsets() offsets {
	var o offsets
	o.floatCookie = l.alignUp(9, l.dalign) // cookie[4] and version[5] come first
	o.dsCnt = l.alignUp(o.floatCookie+8, l.ulong)
	o.rraCnt = o.dsCnt + l.ulong
	o.pdpStep = o.rraCnt + l.ulong
	par := l.alignUp(o.pdpStep+l.ulong, l.dalign)
	o.headerSize = l.alignUp(par+80, max(l.ulong, l.dalign))
	o.dsDefSize = l.alignUp(l.alignUp(40, l.dalign)+80, max(l.ulong, l.dalign)) // name[20], type[20], 10 unions
	o.rraRows = l.alignUp(20, l.ulong)
	o.rraPdp = o.rraRows + l.ulong
	o.rraDefSize = l.alignUp(l.alignUp(o.rraPdp+l.ulong, l.dalign)+80, max(l.ulong, l.dalign))
	o.pdpPrepSize = l.alignUp(l.alignUp(30, l.dalign)+80, max(l.ulong, l.dalign)) // last_ds[30], 10 unions
	o.cdpPrepSize = 80
	o.rraPtrSize = l.ulong
	return o
}

var layouts = func() []layout {
	var out []layout
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		out = append(out, layout{order, 8, 8}, layout{order, 4, 4}, layout{order, 4, 8})
	}
	return out
}()

// liveHeadSizes are the sizes the header of the running state can have: a time_t of 4 or 8 bytes, with or
// without the microseconds that newer versions of RRDtool add.
var liveHeadSizes = []int{8, 16, 4, 12}

// nonsenseError marks the refusal of a layout whose header holds impossible numbers.
type nonsenseError struct{ error }

func (e nonsenseError) Unwrap() error { return e.error }

func unreadable(path, cause, hint string) error {
	return apperr.New("rrd_unreadable", fmt.Sprintf("The file %s cannot be read as an RRDtool file: %s.", path, cause), hint)
}

// Open reads the RRD file at path.
func Open(path string) (*File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, apperr.New("rrd_unreadable", fmt.Sprintf("The file %s cannot be opened: %v.", path, err), "Check the path and the rights to read the file.")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return Read(f, st.Size(), path)
}

// Read parses an RRD file of the given size. name is only used in messages.
func Read(r io.ReaderAt, size int64, name string) (*File, error) {
	const convertHint = "Take the file from the machine that SmokePing runs on, or convert it there with: rrdtool dump FILE.rrd | rrdtool restore - NEW.rrd"
	head := make([]byte, 64)
	if n, err := r.ReadAt(head, 0); n < 24 && err != nil {
		return nil, unreadable(name, "the file is too short", "Choose a file with the ending .rrd that SmokePing wrote.")
	}
	if string(head[:4]) != "RRD\x00" {
		return nil, unreadable(name, "it does not start with the marker of an RRDtool file", "Choose a file with the ending .rrd that SmokePing wrote.")
	}

	// Several layouts can fit the first bytes. The error of the one whose header made sense is the useful one: it
	// tells what is wrong with the file, the others only that their layout is not the one.
	var firstErr, nonsenseErr error
	for _, l := range layouts {
		o := l.offsets()
		if o.floatCookie+8 > len(head) || math.Float64frombits(l.order.Uint64(head[o.floatCookie:])) != floatCookie {
			continue
		}
		file, err := parse(r, size, name, l, o)
		if err == nil {
			return file, nil
		}
		if _, nonsense := err.(nonsenseError); nonsense {
			nonsenseErr = err
		} else if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	if nonsenseErr != nil {
		return nil, nonsenseErr
	}
	return nil, unreadable(name, "it was written by a machine type Smokeping-ng does not know", convertHint)
}

func readUint(b []byte, l layout, size int) uint64 {
	if size == 4 {
		return uint64(l.order.Uint32(b))
	}
	return l.order.Uint64(b)
}

func cString(b []byte) string {
	if i := strings.IndexByte(string(b), 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

func parse(r io.ReaderAt, size int64, name string, l layout, o offsets) (*File, error) {
	head := make([]byte, o.headerSize)
	if _, err := r.ReadAt(head, 0); err != nil {
		return nil, unreadable(name, "the header is cut off", "The file is damaged or was copied only in part. Copy it again.")
	}
	dsCnt := int64(readUint(head[o.dsCnt:], l, l.ulong))
	rraCnt := int64(readUint(head[o.rraCnt:], l, l.ulong))
	step := int64(readUint(head[o.pdpStep:], l, l.ulong))
	if dsCnt < 1 || dsCnt > maxDataSources || rraCnt < 1 || rraCnt > maxArchives || step < 1 || step > maxSteps {
		return nil, nonsenseError{unreadable(name, "the header holds numbers that make no sense", "The file is damaged or was written by a machine type Smokeping-ng does not know.")}
	}

	defs := make([]byte, int(dsCnt)*o.dsDefSize+int(rraCnt)*o.rraDefSize)
	if _, err := r.ReadAt(defs, int64(o.headerSize)); err != nil {
		return nil, unreadable(name, "the list of data sources is cut off", "The file is damaged or was copied only in part. Copy it again.")
	}
	file := &File{Step: step}
	for i := 0; i < int(dsCnt); i++ {
		file.Sources = append(file.Sources, cString(defs[i*o.dsDefSize:][:20]))
	}
	rraDefs := defs[int(dsCnt)*o.dsDefSize:]
	rows := make([]int64, rraCnt)
	var dataBytes int64
	for i := range rows {
		d := rraDefs[i*o.rraDefSize:]
		rows[i] = int64(readUint(d[o.rraRows:], l, l.ulong))
		pdp := int64(readUint(d[o.rraPdp:], l, l.ulong))
		if rows[i] < 1 || pdp < 1 || pdp > maxSteps || rows[i] > 1<<26 {
			return nil, nonsenseError{unreadable(name, "an archive has numbers that make no sense", "The file is damaged or was written by a machine type Smokeping-ng does not know.")}
		}
		file.Archives = append(file.Archives, Archive{Function: cString(d[:20]), PdpPerRow: pdp})
		dataBytes += rows[i] * dsCnt * 8
	}

	fixed := int64(o.headerSize) + dsCnt*int64(o.dsDefSize) + rraCnt*int64(o.rraDefSize) +
		dsCnt*int64(o.pdpPrepSize) + rraCnt*dsCnt*int64(o.cdpPrepSize) + rraCnt*int64(o.rraPtrSize)
	live := int(size - fixed - dataBytes)
	ok := false
	for _, s := range liveHeadSizes {
		if s == live {
			ok = true
		}
	}
	if !ok {
		return nil, unreadable(name, fmt.Sprintf("its size (%d bytes) does not match what its header announces (%d bytes)", size, fixed+dataBytes+8),
			"The file is damaged or was copied only in part. Copy it again, in binary mode if you used FTP.")
	}

	liveOff := int64(o.headerSize) + dsCnt*int64(o.dsDefSize) + rraCnt*int64(o.rraDefSize)
	buf := make([]byte, live)
	if _, err := r.ReadAt(buf, liveOff); err != nil {
		return nil, unreadable(name, "the running state is cut off", "The file is damaged or was copied only in part. Copy it again.")
	}
	if live == 4 || live == 12 {
		file.LastUpdate = int64(int32(l.order.Uint32(buf)))
	} else {
		file.LastUpdate = int64(l.order.Uint64(buf))
	}

	ptrOff := liveOff + int64(live) + dsCnt*int64(o.pdpPrepSize) + rraCnt*dsCnt*int64(o.cdpPrepSize)
	ptrs := make([]byte, int(rraCnt)*o.rraPtrSize)
	if _, err := r.ReadAt(ptrs, ptrOff); err != nil {
		return nil, unreadable(name, "the row pointers are cut off", "The file is damaged or was copied only in part. Copy it again.")
	}
	dataOff := ptrOff + int64(len(ptrs))
	for i := range file.Archives {
		n, cur := rows[i], int64(readUint(ptrs[i*o.rraPtrSize:], l, l.ulong))
		if cur < 0 || cur >= n {
			return nil, unreadable(name, "an archive points outside its rows", "The file is damaged.")
		}
		raw := make([]byte, n*dsCnt*8)
		if _, err := r.ReadAt(raw, dataOff); err != nil {
			return nil, unreadable(name, "the data rows are cut off", "The file is damaged or was copied only in part. Copy it again.")
		}
		dataOff += int64(len(raw))
		// The rows form a ring; cur is the newest one, so the oldest follows it.
		out := make([][]float64, n)
		for k := int64(0); k < n; k++ {
			phys := (cur + 1 + k) % n
			row := make([]float64, dsCnt)
			for d := int64(0); d < dsCnt; d++ {
				row[d] = math.Float64frombits(l.order.Uint64(raw[(phys*dsCnt+d)*8:]))
			}
			out[k] = row
		}
		a := &file.Archives[i]
		a.Rows = out
		res := a.PdpPerRow * step
		a.End = file.LastUpdate - file.LastUpdate%res
	}
	return file, nil
}
