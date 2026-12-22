# Ping settings

Every ping check measures with the global settings. A single host can override four of them, and its step, on
its own page: press **Edit** in the row of the ping check. An empty field follows the global setting; the hint
under the field names its current value. The button **Follow the global settings** clears all own values of the
check. Checks of other kinds (TCP, HTTP, DNS) are described in [checks.md](checks.md).

| Field | Key in the API | Global setting | Default | Range |
| --- | --- | --- | --- | --- |
| Step in seconds | `stepSeconds` | `check.step_seconds` | 30 | 5 to 3600 |
| Pings per round | `settings.count` | `probe.icmp.count` | 20 | 3 to 100 |
| Packet size in bytes | `settings.packetSize` | `probe.icmp.packet_size` | 56 | 16 to 1400 |
| IP version | `settings.ipVersion` | `probe.icmp.ip_version` | `auto` | `auto`, `4`, `6` |
| Source address | `settings.sourceAddress` | `probe.icmp.source_address` | empty | an IP address of this machine |

Changes apply from the next round. The line under the graph names what the check measures, for example
"20 ICMP echo pings every 30 s, 1400 bytes each, IPv6 only, from 2001:db8::5".

## What the fields do

- **Packet size** is the number of data bytes in every ping, without the 8 byte ICMP header and the IP header.
  56 is the classic ping size. Large packets show problems with the path size (MTU) as loss. The lower bound of
  16 bytes holds the marker that assigns an answer to its round.
- **IP version** `4` or `6` restricts the pings to that version. A name that has no address of that version
  counts as unreachable and is stored as a fully lost round; an address of the other version (for example an
  IPv4 address with `6`) is a mistake in the settings and leaves a gap with a message on the host page.
- **Source address** is the address the pings leave from, useful on machines with several interfaces. It must be
  assigned to a network interface of this machine; otherwise the host page says that pings cannot leave from
  it. A source address also decides the IP version when the version is `auto`, and a source address of the
  other version than the one set is refused. Each source address uses its own socket.

## When the name server gives no answer

Since version @@VERSION@@ an outage of the name server no longer looks like an outage of every host with a name.

- Once `probe.icmp.dns_cache_seconds` (default 300) are over, a round asks the name server again. While that server is
  silent or fails, the pings go to the last known address of the name for up to `probe.icmp.dns_outage_hours`
  (default 24, 0 switches this off). The check keeps its state and says that the name could not be renewed, on the
  page of the host and in `notice` of the API.
- A name the name server reports as missing counts as unreachable at once and is stored as a fully lost round.
- A name without a known address, for example right after a start, counts as unreachable too, and the reason names the
  name server.
- `probe.icmp.dns_timeout_ms` (default 10000) limits a question to the name server. A round that knows an address waits
  only as long as for a ping, at least a second; an answer that comes later counts for the next round, so a silent
  name server holds a measuring slot only briefly.

Satellites do the same with their own name server.

The other kinds of checks (TCP, HTTP, sign-ins and so on) measure the lookup as a part of what a user waits for, so an
outage of the name server counts for them as before.

## API

`PATCH /api/v1/checks/{id}` with any of `stepSeconds`, `enabled` and `settings`. `settings` replaces all own
settings of the check; `{}` makes the check follow the global settings again. Values are checked against the
rules of the global settings and refused with a message that names the field and the allowed range.
`GET /api/v1/targets` lists the own settings in `checks[].settings`.
