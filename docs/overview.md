# States and overviews

States from loss and round-trip time exist since version 0.18.0.

Every host, check and place shows a state. The start page lists the hosts with problems first, as larger tiles, then
the folders, then the hosts that answer cleanly and those without data. Every tile shows the state, the median, the
loss and a small graph of the chosen range. A folder page shows its subfolders first, then its hosts, the worst on
top.

The small graphs load for the tiles on and near the screen, all of them in one request, and follow each refresh of
the list. A tile further down loads its graph when it is scrolled into view.

The hosts without a problem have two views, chosen with **Graphs** and **Compact** next to the chips (since version
@@VERSION@@). **Graphs** shows each host as a tile with its small graph. **Compact** shows each host as a short row
with its state, name, place, median and loss, which keeps a list of a hundred hosts short on a phone; compact rows
ask for no graph. A screen narrower than `OVERVIEW_COMPACT_BELOW_PX` (640, in `web/src/defaults.ts`) starts with
Compact, a wider one with Graphs, and the browser remembers the choice. Hosts with a problem always keep their large
tile with a graph.

Tiles and rows take as many columns as fit on the screen, so a wide monitor shows more hosts side by side. The
smallest width of a tile, a large tile and a row is `--card-min`, `--card-min-large` and `--row-min` in
`web/src/ui/theme.css`. Loss below the limits of a host that answers is written in the quiet text color; green, amber
and red report a state.

## The states

| State | Mark | Meaning |
|---|---|---|
| Answers | green circle | The newest rounds stay within the limits below. |
| Degraded | amber triangle | Loss reached the degraded limit, or the median round-trip time is above the slow limit. |
| Down | red square | Loss reached the down limit. With the default of 100 % this means no answer at all. |
| Cannot measure | red square outline | The check itself fails, for example because the server may not send pings. The text says why. |
| No data | grey ring | No round has arrived yet, or the newest round is older than the stale limit. |
| Switched off | faint grey ring | The check is switched off. |

Each state has its own shape, so the mark reads without its color. Lists of hosts and checks show the state as a badge
with its name, followed by the numbers: `Down` · `no answers`, or `Degraded` · `median 41 ms, 15 % loss`.

A host takes the worst state of its checks and places. A folder takes the worst state of the hosts below it and shows
it as a small mark at the corner of its folder symbol, so folders and hosts read apart in the sidebar, in the search
and on the cards. A folder without hosts has no mark. A folder card counts its hosts in trouble and names the worst of
them (`FOLDER_CARD_PROBLEM_NAMES` in `web/src/defaults.ts`).
"What the colors mean" under the tree in the sidebar shows the same table in the interface.

## The interface

The sidebar on the left holds the search, the pages (Overview, Compare, Satellites, Alarms, Settings), buttons for a new
endpoint, a new folder and the import, and the tree of hosts and folders with their marks. The filter field narrows
the tree to the folders whose name matches, with everything inside them, and to the hosts whose name or address
matches. The tree is one stop for the Tab key: Tab reaches the open host or the row the keyboard was on last, the
arrow keys move between rows, left and right fold and unfold a folder, and the row with the keyboard focus carries a
blue ring. A new endpoint or folder goes into the folder that is open, or into the folder of the open host. Below a
width of 1024 pixels the sidebar opens with the menu button; the bar at the top also shows the number of active
alarms.

The browser tab names the page before the product, for example `Fiber uplink · Smokeping-ng`, so tabs, the history
and bookmarks tell the pages apart. An address that no page answers to shows **Page not found** with a button to the
overview. Pages with graphs or tiles (the overview, folders, hosts, Compare) use a wide monitor up to
`--page-max-wide`; pages of text and forms hold to `--page-max` (both in `web/src/ui/theme.css`).

- **Search.** `Ctrl K` (or `Cmd K`) opens the search over hosts, folders, pages and actions. `?` lists all keys.
- **Overview.** The chips at the top show the hosts of one state (`?state=down`, `degraded`, `ok`, `quiet`), the
  buttons next to them choose the range of the small graphs (`?range=`). Both stay in the link.
- **Host page.** The place above the title links to the overview and to each folder above it. The tabs **Graph**,
  **Checks**, **Measured from** and **Traces** keep their choice in the link (`?tab=checks`); **Compare** and the menu **⋯**
  with rename, move, clone and delete sit at the top right.
- **Forms.** Every form opens in a window in the middle of the screen; longer ones (a new endpoint, a check, a rule,
  a channel, a path) get more room and keep their buttons visible while they scroll. Escape closes them. A click
  beside a form closes it while nothing was typed into it; after the first input only its buttons and Escape close
  it. When a form closes, the keyboard focus returns to the button that opened it.
- **Confirmations.** Deleting asks in a dialog that names what goes. Folders, hosts and checks go to the
  [trash](trash.md). Deleting something for good, such as an uplink with measurements, asks to type its name first.
- **Messages.** A short note at the bottom right confirms a saved change or a copied link and closes itself after
  `TOAST_SECONDS` (in `web/src/defaults.ts`).

On a phone, and in a low window such as a phone held sideways, the graph toolbar shows the ranges as `3 h`, `30 h`,
`10 d` and `360 d` and keeps the logarithmic scale, the smoke and the link in one menu at its right end, so the graph
starts higher on the screen (`NARROW_QUERY` in `web/src/defaults.ts`). The graph grows with the height of the window
between the two limits of `--graph-height`. In a low window the bar at the top scrolls away with the page. A long
name of a host or folder wraps onto up to three lines in the title on a phone.

## Settings

The state is computed from the newest rounds of a check. These settings decide it; all of them apply at once.

| Setting | Default | What it does |
|---|---|---|
| `status.recent_rounds` | 3 | Number of newest rounds that count. Loss is taken over all their packets, the median over all their answers. |
| `status.degraded_loss_percent` | 5 | Loss in percent from which an endpoint counts as degraded. |
| `status.down_loss_percent` | 100 | Loss in percent from which an endpoint counts as down. |
| `status.slow_median_ms` | 0 | Median round-trip time in milliseconds above which an endpoint counts as degraded. 0 switches this off. |
| `status.stale_steps` | 3 | An endpoint whose newest round is older than this many measuring steps shows no data. |

The settings page shows every setting with a readable name and its key, grouped as in the list on its left. It finds
settings by name, key or help text, and the switch **Only changed settings** hides the defaults. Changed fields are
marked until they are saved; the bar at the bottom saves all changes with one button or discards them. **Reset**
returns a setting to its default. Settings that are read at start sit folded in their group. Below a width of 1024
pixels a list at the top, which stays in place while the page scrolls, jumps to a group. While the settings load the
page says so; when they cannot be loaded it names the reason and offers **Try again**. With unsaved changes the page
asks before a link, the search or the back button leaves it, and the browser asks before the tab closes or reloads.

## The API

`GET /api/v1/targets` carries the state on every check of a host and on every place of a check:

```json
"status": { "state": "degraded", "loss": 15, "medianMs": 41.2, "at": "2026-12-16T12:07:24Z", "rounds": 3 }
```

`state` is one of `ok`, `degraded`, `down`, `nodata` and `off`. `loss` is in percent; `medianMs` is missing when no
packet came back.
