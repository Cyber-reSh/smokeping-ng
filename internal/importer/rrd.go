package importer

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/rrd"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// RRDOptions come from the settings of the server.
type RRDOptions struct {
	// Function is the consolidation function whose archives are taken over (setting import.rrd_function).
	Function string
	// PingPrefix is the start of the data sources that hold the round-trip times, followed by a number
	// (setting import.rrd_ping_prefix).
	PingPrefix string
	// LossSource names the data source with the number of lost packets per round; empty when there is none
	// (setting import.rrd_loss_source).
	LossSource string
	// MedianSource names the data source with the median; empty when there is none (setting import.rrd_median_source).
	MedianSource string
}

// RRDLevel is the data of one archive, ready to be stored as one condensed level.
type RRDLevel struct {
	BucketSeconds int
	Points        []store.Point
}

// RRDData is what an RRD file holds, converted for Smokeping-ng.
type RRDData struct {
	// Pings is the number of packets SmokePing sent per round.
	Pings  int
	Levels []RRDLevel
}

// ConvertRRD turns the archives of a SmokePing file into condensed points. SmokePing stores the answered
// round-trip times of every round in ascending order in the sources ping1 to pingN (in seconds), the number of lost
// packets in loss and the median in median. A row of an archive that covers several rounds holds the mean of each
// source, which is exactly what a condensed bucket of Smokeping-ng holds.
func ConvertRRD(f *rrd.File, o RRDOptions) (RRDData, error) {
	pingPattern := regexp.MustCompile("^" + regexp.QuoteMeta(o.PingPrefix) + `(\d+)$`)
	type ping struct{ n, index int }
	var pings []ping
	lossAt, medianAt := -1, -1
	for i, name := range f.Sources {
		if m := pingPattern.FindStringSubmatch(name); m != nil {
			n, _ := strconv.Atoi(m[1])
			pings = append(pings, ping{n, i})
		}
		if o.LossSource != "" && name == o.LossSource {
			lossAt = i
		}
		if o.MedianSource != "" && name == o.MedianSource {
			medianAt = i
		}
	}
	if len(pings) == 0 {
		return RRDData{}, apperr.New("rrd_no_pings",
			fmt.Sprintf("The file holds the data sources %s, but none of them starts with %q followed by a number.", strings.Join(f.Sources, ", "), o.PingPrefix),
			"Only files of ping probes can be imported. If your probe names its sources differently, change the setting import.rrd_ping_prefix.")
	}
	sort.Slice(pings, func(i, j int) bool { return pings[i].n < pings[j].n })

	data := RRDData{Pings: len(pings)}
	seen := map[int]bool{}
	for _, a := range f.Archives {
		if !strings.EqualFold(a.Function, o.Function) {
			continue
		}
		resolution := a.Resolution(f.Step)
		if resolution < 1 || resolution > math.MaxInt32 || seen[int(resolution)] {
			continue
		}
		seen[int(resolution)] = true
		level := RRDLevel{BucketSeconds: int(resolution)}
		for r, row := range a.Rows {
			lost, lossKnown := 0.0, false
			if lossAt >= 0 && !math.IsNaN(row[lossAt]) {
				lost, lossKnown = math.Min(math.Max(row[lossAt], 0), float64(len(pings))), true
			}
			var ranks []float64
			for _, p := range pings {
				if v := row[p.index]; !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
					ranks = append(ranks, v*1000)
				}
			}
			if len(ranks) == 0 && !lossKnown {
				continue // the row holds nothing: SmokePing was not running
			}
			sort.Float64s(ranks)
			sent := len(pings) * int(a.PdpPerRow)
			p := store.Point{
				At:    time.Unix(a.RowEnd(r, f.Step)-resolution, 0).UTC(),
				Sent:  sent,
				Loss:  lost / float64(len(pings)),
				Ranks: ranks,
			}
			if !lossKnown && len(ranks) > 0 {
				p.Loss = 1 - float64(len(ranks))/float64(len(pings))
				if p.Loss < 0 {
					p.Loss = 0
				}
			}
			if len(ranks) > 0 { // a bucket without any answer has no median
				var m float64
				if medianAt >= 0 && !math.IsNaN(row[medianAt]) && row[medianAt] >= 0 {
					m = row[medianAt] * 1000
				} else if m = ranks[len(ranks)/2]; len(ranks)%2 == 0 {
					m = (ranks[len(ranks)/2-1] + ranks[len(ranks)/2]) / 2
				}
				p.Median = &m
			}
			level.Points = append(level.Points, p)
		}
		if len(level.Points) > 0 {
			data.Levels = append(data.Levels, level)
		}
	}
	if len(data.Levels) == 0 {
		return data, apperr.New("rrd_no_data",
			fmt.Sprintf("The file holds no measurements in archives of the kind %s.", o.Function),
			"Check that SmokePing wrote data into the file, or choose another kind in the setting import.rrd_function.")
	}
	sort.Slice(data.Levels, func(i, j int) bool { return data.Levels[i].BucketSeconds < data.Levels[j].BucketSeconds })
	return data, nil
}

// Window cuts points to what may be stored: nothing that reaches into the time Smokeping-ng measured itself (when
// ownSince is not the zero time) and, for the levels Smokeping-ng condenses itself, nothing older than the retention
// of that level, because the housekeeping would delete it right away.
func (d RRDData) Window(ownSince, now time.Time, levels []store.Level) RRDData {
	retention := map[int]int{}
	for _, l := range levels {
		retention[l.BucketSeconds] = l.RetentionDays
	}
	out := RRDData{Pings: d.Pings}
	for _, lv := range d.Levels {
		kept := RRDLevel{BucketSeconds: lv.BucketSeconds}
		bucket := time.Duration(lv.BucketSeconds) * time.Second
		var oldest time.Time
		if days, ok := retention[lv.BucketSeconds]; ok {
			oldest = now.Add(-time.Duration(days) * 24 * time.Hour)
		}
		for _, p := range lv.Points {
			if !ownSince.IsZero() && p.At.Add(bucket).After(ownSince) {
				continue
			}
			if !oldest.IsZero() && p.At.Before(oldest) {
				continue
			}
			kept.Points = append(kept.Points, p)
		}
		if len(kept.Points) > 0 {
			out.Levels = append(out.Levels, kept)
		}
	}
	return out
}

// MatchRRDPath finds the host that belongs to the path of an RRD file below the data folder of SmokePing, such as
// "Customers/Berlin/Router.rrd". The folders and the file name are compared with the names of the folders and the
// host, ignoring case, the ending .rrd, and the difference between a space, an underscore and a hyphen. Leading parts
// of the path that name nothing in the tree (the data folder itself, for example) are dropped, longest match first. ok is false when no host fits or more than one fits.
func MatchRRDPath(path string, targets []store.Target) (store.Target, bool) {
	parts := strings.FieldsFunc(strings.ReplaceAll(path, "\\", "/"), func(r rune) bool { return r == '/' })
	if len(parts) == 0 {
		return store.Target{}, false
	}
	last := len(parts) - 1
	parts[last] = strings.TrimSuffix(parts[last], filepathExt(parts[last]))
	for i := range parts {
		parts[i] = foldName(parts[i])
	}
	children := map[int64][]store.Target{}
	for _, t := range targets {
		children[t.ParentID] = append(children[t.ParentID], t)
	}
	// reach collects the hosts below the folders in parents that the parts lead to.
	var reach func(parents []int64, rest []string) map[int64]store.Target
	reach = func(parents []int64, rest []string) map[int64]store.Target {
		hosts := map[int64]store.Target{}
		var next []int64
		for _, parent := range parents {
			for _, c := range children[parent] {
				if foldName(c.Name) != rest[0] {
					continue
				}
				if len(rest) == 1 && c.Kind == store.KindHost {
					hosts[c.ID] = c
				} else if len(rest) > 1 && c.Kind == store.KindFolder {
					next = append(next, c.ID)
				}
			}
		}
		if len(rest) > 1 && len(next) > 0 {
			return reach(next, rest[1:])
		}
		return hosts
	}
	known := map[string]bool{}
	for _, t := range targets {
		known[foldName(t.Name)] = true
	}
	for start := 0; start < len(parts); start++ {
		// The first remaining part may name a folder or host anywhere in the tree, so begin at every folder.
		roots := []int64{0}
		for _, t := range targets {
			if t.Kind == store.KindFolder {
				roots = append(roots, t.ID)
			}
		}
		hosts := reach(roots, parts[start:])
		if len(hosts) == 1 {
			for _, h := range hosts {
				return h, true
			}
		}
		if len(hosts) > 1 || known[parts[start]] {
			return store.Target{}, false // ambiguous, or a real folder of the tree that does not lead to a host
		}
	}
	return store.Target{}, false
}

func filepathExt(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 && strings.EqualFold(name[i:], ".rrd") {
		return name[i:]
	}
	return ""
}

// foldName makes names comparable: lower case, and spaces, underscores and hyphens count as equal.
func foldName(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '_', '-':
			return '_'
		}
		return r
	}, strings.ToLower(strings.TrimSpace(s)))
}
