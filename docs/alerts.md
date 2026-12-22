# Alarms

Smokeping-ng checks every finished round of every check (ping, TCP, HTTP and DNS, see [checks.md](checks.md)) against your alert rules. When a rule fires, the
alarm shows up on the **Alarms** page, as a red notice above every page and as a marker in the tree of hosts. On a
phone the notice takes one line with the number of alarms; wider screens name the hosts as well. The
history keeps every alarm that started and ended.

## A rule in plain words

A rule says: *the measured value stays beyond a limit for some rounds in a row*.

| Part | Meaning |
|---|---|
| Applies to | Every host, one folder (all hosts below it) or one host. |
| Kind of check | Every kind, or one of Ping, TCP, HTTP and DNS. The rule looks at checks of that kind only. |
| Measured value | **Packet loss** in percent, or the **median** round trip time in milliseconds. |
| Starts when above | The limit that must be exceeded. |
| Rounds in a row to start | How many rounds in a row must be above the limit. One good round starts the count again. |
| Ends when at or below | A second limit. It must not be higher than the starting limit. |
| Rounds in a row to end | How many rounds in a row must be at or below the second limit. |

Two limits keep an alarm from flickering: a value between the two limits neither starts nor ends an alarm.

Starting points in the form: *Host is down* (loss above 99 %), *Packet loss* (above 20 %) and *Slow answers* (median
above 100 ms).

Rules that existed before checks of other kinds arrived look at ping checks only. They keep their behavior after the
update and do not fire on new TCP, HTTP or DNS checks of the same host. New rules take their kind from the setting
`alerts.default_check_kind`; empty means every kind. The sentence of a rule ends with its scope, for example
"It looks at HTTP checks only." The message of an alarm names the check for every kind except ping: `Loss on
"router / HTTPS /health" is 100 %.`

A round in which no ping was answered counts as above the limit for the **median** and never as below it. Rounds that
were not measured at all (the machine slept, the server was stopped) are gaps and do not count either way.

## What happens to alarms

- An alarm is stored, so it survives a restart of the server and continues where it was.
- Turning a rule off, deleting it or removing the host ends its alarms. The history then says why.
- Changing the limits of a rule starts the count of rounds again.
- The history keeps the names of the rule and the host as they were, even after they are deleted.
- When an alarm starts, Smokeping-ng measures the path to the host. The history links the trace with **Show path**
  (see [traceroute.md](traceroute.md)).

## Settings

| Setting | Default | What it does |
|---|---|---|
| `alerts.default_raise_rounds` | 3 | Rounds to start, preset for new rules. |
| `alerts.default_clear_rounds` | 3 | Rounds to end, preset for new rules. |
| `alerts.default_check_kind` | empty | The kind of check new rules apply to (`icmp`, `tcp`, `http`, `dns`); empty means every kind. |
| `alerts.max_rounds` | 100 | The most rounds in a row a rule may ask for. |
| `alerts.history_days` | 90 | How long the history is kept. |
| `alerts.history_page_size` | 100 | How many history entries the page and the API show. |
| `alerts.place_settle_seconds` | 60 | How long an alarm of a check over several places waits for the other places, so that one message names them all. |

## API

All paths need a signed-in session.

| Method and path | What it does |
|---|---|
| `GET /api/v1/alerts` | `{"active": [...], "events": [...]}`: the alarms now and the newest history entries. `?limit=` shows fewer entries. |
| `GET /api/v1/alert-rules` | The rules with a `sentence` that describes each in plain words, and the defaults. |
| `POST /api/v1/alert-rules` | Create a rule: `{"metric": "loss", "raiseAbove": 20}`. Optional: `name`, `targetId` (0 means every host), `checkKind` (empty means every kind), `raiseRounds`, `clearBelow` (default: the starting limit), `clearRounds`, `enabled`. |
| `PATCH /api/v1/alert-rules/{id}` | Change the fields you send. |
| `DELETE /api/v1/alert-rules/{id}` | Delete a rule and end its alarms. |

Errors answer with a readable message and the next step, for example when the ending limit is higher than the
starting limit.

## Places

A check that measures from several [places](places.md) has an alarm per place, named `"router via Uplink B"`. The alarms
of one check that start or end close together are sent as one message: it starts with `On every place.` or
`Only on place Uplink B.` and lists the single messages. The first alarm waits `alerts.place_settle_seconds`
(default 60, 0 to 600) for the others; alarms that arrive within `notify.group_window_seconds` are joined as well.
The history keeps one entry per place.

## Notifications

Alarms are shown in the interface and the API. Channels carry them to ntfy, Telegram, Mattermost, email, webhooks and
more; see [notifications](notifications.md).
