# States and overviews

States from loss and round-trip time exist since version @@VERSION@@.

Every host, check and path shows a state. The start page lists the hosts with problems first, and a folder page
shows its hosts as lines with a small smoke graph, the worst on top.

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

A host takes the worst state of its checks and paths. A folder takes the worst state of the hosts below it.
"What the colors mean" under the endpoints in the sidebar shows the same table in the interface.

## The interface

The sidebar on the left holds the pages (Overview, Compare, Paths, Alarms, Settings), **Add endpoint**, the import and
the tree of endpoints with their marks. On a phone it opens with the menu button; the bar at the top also shows the
number of active alarms. A host or folder page names its place above the title, with links to the overview and to
each folder above it. On a phone the graph toolbar shows the ranges as `3 h`, `30 h`, `10 d` and `360 d`; custom
range, logarithmic scale and the link of the graph sit in its menu **…**.

## Settings

The state is computed from the newest rounds of a check. These settings decide it; all of them apply at once.

| Setting | Default | What it does |
|---|---|---|
| `status.recent_rounds` | 3 | Number of newest rounds that count. Loss is taken over all their packets, the median over all their answers. |
| `status.degraded_loss_percent` | 5 | Loss in percent from which an endpoint counts as degraded. |
| `status.down_loss_percent` | 100 | Loss in percent from which an endpoint counts as down. |
| `status.slow_median_ms` | 0 | Median round-trip time in milliseconds above which an endpoint counts as degraded. 0 switches this off. |
| `status.stale_steps` | 3 | An endpoint whose newest round is older than this many measuring steps shows no data. |

The settings page shows every setting with a readable name and its key, finds settings by name, key or help text and
saves all changes with one button. Settings that are read at start sit folded in their group.

## The API

`GET /api/v1/targets` carries the state on every check of a host and on every path of a check:

```json
"status": { "state": "degraded", "loss": 15, "medianMs": 41.2, "at": "2026-12-16T12:07:24Z", "rounds": 3 }
```

`state` is one of `ok`, `degraded`, `down`, `nodata` and `off`. `loss` is in percent; `medianMs` is missing when no
packet came back.
