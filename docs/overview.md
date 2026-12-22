# States and overviews

States from loss and round-trip time exist since version 0.18.0.

Every host, check and place shows a state. The start page lists the hosts with problems first, as larger tiles, then
the folders, then the hosts that answer cleanly and those without data. Every tile shows the state, the median, the
loss and a small graph of the chosen range. A folder page shows its subfolders first, then its hosts, the worst on
top.

The small graphs load for the tiles on and near the screen, all of them in one request, and follow each refresh of
the list. A tile further down loads its graph when it is scrolled into view.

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
matches; the arrow keys move through it. A new endpoint or folder goes into the folder that is open, or into the
folder of the open host. On a phone the sidebar opens with the menu button; the bar at the top also
shows the number of active alarms.

- **Search.** `Ctrl K` (or `Cmd K`) opens the search over hosts, folders, pages and actions. `?` lists all keys.
- **Overview.** The chips at the top show the hosts of one state (`?state=down`, `degraded`, `ok`, `quiet`), the
  buttons next to them choose the range of the small graphs (`?range=`). Both stay in the link.
- **Host page.** The place above the title links to the overview and to each folder above it. The tabs **Graph**,
  **Checks**, **Measured from** and **Traces** keep their choice in the link (`?tab=checks`); **Compare** and the menu **⋯**
  with rename, move, clone and delete sit at the top right.
- **Forms.** Every form opens in a window in the middle of the screen; longer ones (a new endpoint, a check, a rule,
  a channel, a path) get more room and keep their buttons visible while they scroll. Escape closes them.
- **Confirmations.** Deleting asks in a dialog that names what goes. Folders, hosts and checks go to the
  [trash](trash.md). Deleting something for good, such as an uplink with measurements, asks to type its name first.
- **Messages.** A short note at the bottom right confirms a saved change or a copied link and closes itself after
  `TOAST_SECONDS` (in `web/src/defaults.ts`).

On a phone the graph toolbar shows the ranges as `3 h`, `30 h`, `10 d` and `360 d` and wraps its other tools onto a
second line.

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
returns a setting to its default. Settings that are read at start sit folded in their group.

## The API

`GET /api/v1/targets` carries the state on every check of a host and on every place of a check:

```json
"status": { "state": "degraded", "loss": 15, "medianMs": 41.2, "at": "2026-12-16T12:07:24Z", "rounds": 3 }
```

`state` is one of `ok`, `degraded`, `down`, `nodata` and `off`. `loss` is in percent; `medianMs` is missing when no
packet came back.
