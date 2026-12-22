# The graph and its tools

The tab **Graph** of every host shows the smoke graph in a frame with its toolbar on top and the numbers of the range
below it. A host with several checks or places gets a choice for each in the toolbar.

The graph grows with the height of the window (`--graph-height` in `web/src/ui/theme.css`, between 11rem and 44rem)
and with the width of the screen up to `--page-max-wide`. On a narrow screen or in a low window the switches
**Logarithmic scale** and **Smoke** and the link to the view sit in the menu **Display of the graph** at the right end
of the toolbar.

## What the graph shows

- **Smoke.** Gray bands from the sorted pings of every round, darker toward the median. The switch **Smoke** hides
  them when only the median matters.
- **Median line and dots.** Every round is a dot on the median line. The color of the dot follows the packet loss of
  that round (loss color steps, setting `graph.loss_color_steps`). Dots appear when the points lie far enough apart.
- **Loss columns.** A faint column in the loss color stands behind every round that lost pings, so a lossy stretch
  stands out even when the median stays low.
- **Outages.** A tinted column marks rounds without any answer, and the line breaks there.
- **Gaps.** The line also breaks where rounds are missing. A part of the range that was measured with a longer interval
  than today keeps its line, as soon as three distances between rounds in a row are about the same.
- **Logarithmic scale.** The switch **Logarithmic scale** spreads small latencies apart when a few values are far
  larger than the rest.

## Where the time goes

Under the graph of a TCP, HTTP or sign-in check the panel **Where the time goes** breaks the time down into name
lookup, connection, TLS and the other stages: one bar with the median of every stage in the range and a chart with
one column per moment. See [checks.md](checks.md#where-the-time-goes).

## The legend under the graph

Like the legend of the original SmokePing: average, highest, lowest, latest value and standard deviation of the median
round trip time, average, highest, lowest and latest packet loss, the color key for the loss, and one line saying what
is measured (for example "20 ICMP echo pings every 30 s"). The numbers cover the range on screen.

## Range tools

| Tool | What it does |
| --- | --- |
| 3 hours, 30 hours, 10 days, 360 days | Preset ranges that end now. |
| Custom range | Opens two date and time fields. Wrong input gets an explanation, for example when the start lies after the end. |
| Drag across the graph | Zooms into the dragged section. |
| Zoom in, Zoom out | Halves or doubles the range around its middle. |
| Earlier, Later | Moves the range by half of its length. |
| Back to live | Returns to the preset range ending now. |
| Copy link | Copies a link that opens exactly this view and confirms it with a short message. |
| Save as image | Downloads a PNG with title, range, graph, legend and probe line. |

Keyboard (graph focused): arrow left and right move the range, `+` and `-` zoom, `0` or `Home` return to the preset,
double click does the same. Ctrl or Cmd with the mouse wheel zooms around the pointer.

The longest range is 360 days; the shortest zoom is 2 minutes (`MIN_SPAN_SECONDS` in `web/src/defaults.ts`).

## Comparing hosts

The page **Compare** (sidebar) shows several hosts in one graph. The median round trip time of every host is a line in
its own color on shared axes, so that a slow link and a fast one can be read against each other.

- **Choosing hosts.** The list under "Choose hosts" holds all hosts; tick up to 8. A host page has the button
  "Compare with other hosts", a folder page has "Compare hosts".
- **Table.** Under the graph every host has a row with average, highest, lowest and latest median and the packet
  loss of the range. The checkbox in the row switches the line on or off (the axis adapts), the cross takes the host
  out of the comparison. The search above the list finds a host by name or address.
- **Loss.** A round with lost packets gets a short mark in the lowest lane of the graph (one lane per host) and, when
  the rounds lie far apart, a hollow ring on the line. A round without any answer is a faint column in the host's
  color and breaks the line.
- **Tools.** The range tools, the logarithmic scale, zoom by dragging, keyboard, Ctrl+wheel, links and PNG export work
  as on a host page. The smoke is left out, because the bands of several hosts would hide each other.
- **Hover.** The tooltip lists the value of every visible host at the time under the pointer.

Screenshot with four hosts and the tooltip: [compare-dark.jpg](https://github.com/brightcolor/spng/blob/main/docs/acceptance/compare-dark.jpg).

The link carries the hosts by their public IDs: `/compare?hosts=h7k2m9qx4t,b3n8r2s6wa&range=30h&scale=log`. Hosts
that do not exist any more are left out
and the page says so.

## Links

The page of a folder or host has the address `/targets/<public ID>`, for example `/targets/h7k2m9qx4t`. The public ID is
a random text of 10 lower-case letters and digits that each item gets when it is created (since version 0.26.0);
it says nothing about the number or order of the items. Links with the internal number, such as `/targets/9`, still
open the page.

The view is part of the address, so it can be bookmarked and shared:

| Parameter | Meaning |
| --- | --- |
| `range=30h` | A preset (`3h`, `30h`, `10d`, `360d`). |
| `from=` and `to=` | A fixed range as ISO times or epoch seconds. Replaces `range`. |
| `scale=log` | Logarithmic scale. |
| `smoke=off` | Smoke hidden. |
| `hosts=h7k2m9qx4t,b3n8r2s6wa` | Hosts of the comparison page, by their public IDs. |

## API

`GET /api/v1/targets/{id}/series` also returns `probe` with `kind`, `count` (pings per round) and `stepSeconds`, and
`bucketSeconds` is the real distance between points, also when the server merged points to fit `max_points`.
`GET /api/v1/series?checks=4,7,9` answers the points of several checks at once; the cards of the overview use it.
