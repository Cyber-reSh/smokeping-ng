package trace

import (
	"fmt"

	"github.com/brightcolor/smokeping-ng/internal/config"
)

const (
	lossNote     = "Loss from this hop on."
	rateLimited  = "Many routers answer test packets with low priority. This loss does not continue further down the path."
	jumpNoteForm = "Latency jumps by %.0f ms here."
)

// MarkNotable sets Notable and Note on the hops of a path. A hop is notable when it loses at least lossPercent
// of the test packets and no later router answers better, or when its average round trip is more than jumpMs
// longer than that of the last router before it that answered. Loss that disappears further down the path
// is not notable: routers often answer test packets with low priority although they forward traffic well.
// Earlier marks are cleared first.
func MarkNotable(hops []Hop, lossPercent, jumpMs float64) {
	for i := range hops {
		hops[i].Notable, hops[i].Note = false, ""
	}
	prevAvg, havePrev := 0.0, false
	for i := range hops {
		h := &hops[i]
		if h.Sent > 0 && h.LossPercent >= lossPercent {
			if laterAnswersBetter(hops[i+1:], lossPercent) {
				h.Note = rateLimited
			} else {
				h.Notable, h.Note = true, lossNote
			}
		}
		if h.Received > 0 {
			if havePrev && h.AvgMs-prevAvg > jumpMs {
				note := fmt.Sprintf(jumpNoteForm, h.AvgMs-prevAvg)
				if h.Note == "" || !h.Notable {
					h.Note = note
				} else {
					h.Note += " " + note
				}
				h.Notable = true
			}
			prevAvg, havePrev = h.AvgMs, true
		}
	}
}

// MarkForSettings is MarkNotable with the limits of the settings trace.highlight_loss_percent and
// trace.highlight_jump_ms.
func MarkForSettings(hops []Hop, v config.Values) {
	MarkNotable(hops, float64(v.Int("trace.highlight_loss_percent")), float64(v.Int("trace.highlight_jump_ms")))
}

// laterAnswersBetter reports whether a router after the current one answers and loses less than the limit.
func laterAnswersBetter(later []Hop, lossPercent float64) bool {
	for _, h := range later {
		if h.Received > 0 && h.LossPercent < lossPercent {
			return true
		}
	}
	return false
}

func hostOf(h Hop) string {
	switch {
	case h.Name != "" && h.Address != "":
		return fmt.Sprintf("%s (%s)", h.Name, h.Address)
	case h.Address != "":
		return h.Address
	}
	return "no answer"
}

func hopsText(n int) string {
	if n == 1 {
		return "1 hop"
	}
	return fmt.Sprintf("%d hops", n)
}

// Summarize describes a path in a few sentences for notifications and lists. Call MarkNotable first.
func Summarize(r Result) string {
	last := -1
	for i, h := range r.Hops {
		if h.Received > 0 {
			last = i
		}
	}
	if last < 0 {
		return fmt.Sprintf("Path to %s: no router answered.", r.Address)
	}
	if !r.Reached {
		tail := "the hops after it were silent."
		if last == len(r.Hops)-1 {
			tail = "the trace ended there."
		}
		h := r.Hops[last]
		return fmt.Sprintf("Path to %s: the destination did not answer. The last hop that answered is hop %d (%s); %s", r.Address, h.TTL, hostOf(h), tail)
	}
	for _, h := range r.Hops {
		if h.Notable {
			return fmt.Sprintf("Path to %s: %s. First problem at hop %d (%s): %s", r.Address, hopsText(len(r.Hops)), h.TTL, hostOf(h), h.Note)
		}
	}
	return fmt.Sprintf("Path to %s: %s, no problem on the way.", r.Address, hopsText(len(r.Hops)))
}
