# Path trace

A path trace (traceroute) lists the routers between Smokeping-ng and a host, one line per hop, with the loss and the
round trip time of each. When a host stops answering, the path shows where on the way the packets stop.

## When a path is measured

- **When an alarm starts.** Smokeping-ng measures the path to the host of the alarm at once and stores it with the
  alarm. The notification waits a few seconds for it and adds one line, for example
  `Path to 192.0.2.10: 7 hops. First problem at hop 4 (p-fra.example.net): Loss from this hop on.`
  The alarm history shows a **Show path** link next to the alarm.
- **On demand.** The host page has a **Trace the path now** button under the graph. The page lists the recent traces
  of the host, and a click opens the hop table.

A second alarm of the same host within `trace.min_interval_seconds` starts no new trace, so a flapping host does not
trace again and again. Alarms that end and alarms combined into a summary message carry no path.

## Reading a path

| Column | Meaning |
|---|---|
| Hop | Number of the router on the way. |
| Host | Name and address of the router, or "no answer" when it did not reply. |
| Loss | Share of the test packets that got no answer from this router. |
| Min, Avg, Max | Round trip time in milliseconds. |

Rows with a red mark are the hops that matter: loss that continues down the path, or a jump in the round trip time.

Many routers answer test packets with low priority or not at all, while they forward normal traffic without trouble.
Loss at a router whose followers answer without loss is harmless, and the table says so in the note of that row.
Loss that starts at a hop and stays until the destination points at the link behind that router.

## The right to open raw sockets

Pings use unprivileged sockets. A trace sends packets with a rising time to live and reads the answers of the
routers, which needs raw ICMP sockets and so the capability `CAP_NET_RAW`.

| Installation | What to do |
|---|---|
| Docker image | Already prepared: the program in the image carries the file right. Docker grants `NET_RAW` by default, and [docker-compose.yml](https://github.com/brightcolor/spng/blob/main/docker-compose.yml) lists `cap_add: [NET_RAW]` explicitly. A container that drops all capabilities (`cap_drop: [ALL]`) needs `cap_add: [NET_RAW]` for traces; it starts and pings without it. |
| Single file | `sudo setcap cap_net_raw+ep /usr/local/bin/spng` |
| Service from `spng install` (Linux) | Nothing. The service unit grants the capability. |

Without the right, the button and the command answer `trace_no_permission` with the steps above. Pings keep working.

## The command

```sh
spng trace 1.1.1.1
```

measures the path once and prints the hop table with a one-line summary. The settings below apply from the
configuration file and the environment, for example `SPNG_TRACE_MAX_HOPS=20 spng trace 1.1.1.1`.

## Settings

All settings are on the settings page and can also be given in the configuration file or as environment variables.

| Setting | Default | What it does |
|---|---|---|
| `trace.enabled` | on | Switches the path trace on or off. |
| `trace.on_alarm` | on | Measures the path when an alarm starts. The button works either way. |
| `trace.max_hops` | 30 | The highest number of routers a trace follows. |
| `trace.probes_per_hop` | 3 | Test packets per router. More packets show loss more reliably. |
| `trace.timeout_ms` | 1000 | How long a trace waits for the answers of one hop. |
| `trace.give_up_after_silent_hops` | 5 | A trace stops after this many silent routers in a row. |
| `trace.resolve_names` | on | Looks up the host name of every router. |
| `trace.min_interval_seconds` | 300 | The least time between two automatic traces of one host. 0 traces at every alarm. |
| `trace.queue_max_seconds` | 300 | A trace for an alarm that waited longer than this for a free place is left out. |
| `trace.max_concurrent` | 2 | How many traces run at the same moment. |
| `trace.keep_days` | 30 | How long saved traces are kept. |
| `trace.notification_wait_seconds` | 10 | How long a notification waits for the trace of its alarm. 0 does not wait. |
| `trace.highlight_loss_percent` | 30 | Loss at a router that counts as a problem. |
| `trace.highlight_jump_ms` | 50 | Jump of the round trip time that counts as a problem. |

A trace uses the IP version and the source address of the ping settings of the host (see
[ping-settings.md](ping-settings.md)).

## API

All paths need a signed-in session.

| Method and path | What it does |
|---|---|
| `POST /api/v1/targets/{id}/traces` | Measures the path to the host now and answers `{"trace": {...}}` when the trace is over. |
| `GET /api/v1/targets/{id}/traces` | `{"traces": [...]}`: the saved traces of the host, newest first. `?limit=` shows fewer. |
| `GET /api/v1/traces/{id}` | One saved trace with its hops. |

Every entry of the alarm history in `GET /api/v1/alerts` has a `traceId` (0 when the alarm has no trace).
