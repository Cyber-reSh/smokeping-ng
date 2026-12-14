# Smoke graph: comparison with the original SmokePing

Purpose: the smoke graph is the part of SmokePing people value most, so it stays recognizable. This page lists what
carries over, what is different on purpose, and what still needs a side-by-side look at the original.

Screenshots of the new graph (synthetic data: a branch-office link with jitter, a level shift at about 14:50, 12 %
random loss and one full outage at about 16:05):

- [dark](graph-dark-loss-and-outage.jpg)
- [light](graph-light-loss-and-outage.jpg)

## Carried over from the original

| Property | Original SmokePing | Smokeping-ng |
| --- | --- | --- |
| Data per round | 20 pings, sorted | 20 pings per round by default (setting `probe.icmp.count`), sorted |
| Median line | green line through the median of each round | line through the median of each round |
| Line color | by packet loss, from green (none) through blue and purple to red | by packet loss with the same progression: green, blue, violet, magenta, red; the shares and colors are a setting (`graph.loss_color_steps`) |
| Smoke | nested gray bands between the rank values, darker toward the median | floor(n/2) nested translucent bands; band k spans rank k to rank n-1-k, the overlap gives the dark core |
| Loss in the smoke | lost pings reduce the number of ranks | same: a round with fewer answers has fewer bands, and the missing ones collapse onto the median |
| Time ranges | 3 hours, 30 hours, 10 days, 360 days | the same four ranges |
| Rollups | consolidated rank values per time bucket | rank values per bucket are averaged, loss is weighted by packets |

## Different on purpose

| Topic | Change | Reason |
| --- | --- | --- |
| Drawing | Canvas in the browser instead of a server-side image | Zoom by dragging, exact values on hover, dark mode, sharp on every screen. |
| Full outage | A tinted column marks rounds without any answer and the median line breaks there | The old graph shows an unexplained hole. |
| Data gaps | The line breaks where two rounds lie more than 1.5 steps apart | A stopped server or probe is visible as a gap instead of a straight line. |
| Interaction | Tooltip with time, median, range and loss; table view of the same values | Readable for screen readers and for anyone who prefers numbers. |
| Colors | Palette follows light and dark mode | Same graph in both. |

## Closer to the original in the second iteration

The graph now carries the elements people know from SmokePing graphs (see [the tools](../graph.md)):

| Element in the original | Smokeping-ng |
| --- | --- |
| Legend lines "median rtt" and "packet loss" with avg, max, min, now and sd | Two legend rows with the same numbers for the range on screen |
| Loss color legend (0, 1/20, 2/20 ...) | Color key under the graph with the shares from the setting `graph.loss_color_steps` |
| Probe line "20 ICMP Echo Pings (56 Bytes) every 300s" | "20 ICMP echo pings every 30 s", taken from the settings of the server (packet size is not a setting yet) |
| Dots on the median line in loss colors | Dot per round when the points lie far enough apart |
| Cyan vertical stripes for loss | Faint columns in the loss color behind lossy rounds |
| Title "Last 30 Hours" | Title above the graph, also in the PNG export |

Added beyond the original: custom range, zoom and move buttons, Ctrl and wheel zoom, keyboard control, logarithmic
scale, smoke switch, links to a view and PNG export. Screenshot with the exported image on top of the screen:
[graph-dark-legend-and-export.jpg](graph-dark-legend-and-export.jpg).

Deviations on purpose: the legend sits below the graph as text that scales with the page, the colors follow the light
and dark mode, and the y axis starts at 0 on the linear scale.

## Still to confirm

- [ ] Loss color shares and shades compared with the original's color legend.
- [ ] Side by side with a graph from a running SmokePing for the same target: shade of the smoke and thickness of the median line.
- [ ] Opinion on the smoke strength (light 16 %, dark 14 % opacity per band) and whether the default of 20 pings per round is kept.

Approval of this comparison closes stage 1.
