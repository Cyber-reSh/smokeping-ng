# Checks

A check is anything that yields round-trip times and loss per round. Every check measures a few times per round,
stores the sorted values and shows them in the smoke graph. Alarm rules, path traces, notifications and retention
work the same way for every kind. A host can have any number of checks; its page shows one card per check.

Kinds beyond ping exist since version 0.13.0.

| Kind | What a round measures | What counts as lost |
| --- | --- | --- |
| `icmp` (Ping) | The time of every echo answer. | A ping without an answer. |
| `tcp` | The time until the connection is open. The connection closes at once. | Port closed, timeout, network error. |
| `http` (also HTTPS, API, MCP) | The time from the start of the request, including name lookup, connection and TLS, to the end of the answer header. | Error, timeout, a status outside the accepted list, expected text missing. |
| `dns` | The duration of one query. | No answer, an error code, an empty answer, expected value missing. |
| `imap` (Mail sign-in) | The time from the start of the connection, TLS included, to the server's OK on the sign-in (or on opening INBOX). | Connection or TLS error, invalid certificate, timeout, refused sign-in. |
| `jmap` (Mail sign-in) | The time from the start of the connection, TLS included, to the complete JMAP session (or the answer to `Mailbox/get`). | Connection or TLS error, invalid certificate, timeout, status 401 or 403, an answer that is no JMAP session. |

The label of a check follows from its kind and settings: "Ping", "TCP 443", "HTTPS /health", "DNS A example.org",
"IMAP probe@example.org".
It appears in the row of the check, in alarm messages and in the history.

## Adding a check

Open the host, switch to the tab **Checks** and press **Add check**. The form opens in a window in the middle of the screen. Pick the kind, fill in the fields of the kind and press **Test now** to
measure one round without saving anything. The result reads "3 of 3 answered, median 12.4 ms", or it names the reason
of a lost round, for example "Connection refused: nothing listens on port 22."

Every field has a global setting that applies while the field stays empty. The hint under the field names its
current value. **Edit** on a card opens the same form with the values of the check. The kind of an existing check
stays as it is; add a second check for another kind.

A check can also be added to a folder; every host in it measures the check then. See [folders.md](folders.md).

When you add a new endpoint, Smokeping-ng tries the ports of `detect.ports` and proposes a check for every open
port: HTTPS for the ports of `detect.https_ports`, HTTP for `detect.http_ports`, TCP for the others, next to the
ping. Every proposal comes with a tick; the endpoint receives the ticked ones. Hosts outside `target.allowed_networks`
are refused as before.

## Settings of a check

An empty value follows the global setting. `stepSeconds` (5 to 3600) applies to every kind and follows
`check.step_seconds`.

| Kind | Keys in `settings` |
| --- | --- |
| all | `count`, `ipVersion` (`auto`, `4`, `6`), `sourceAddress` |
| `icmp` | `packetSize` |
| `tcp` | `port` (required, 1 to 65535), `lookup` |
| `http` | `scheme` (`http`, `https`), `port`, `path`, `method` (`GET`, `HEAD`, `POST`), `body`, `headers`, `serverName`, `okStatus`, `expectText`, `followRedirects`, `verifyCertificate` (`on`, `off`), `lookup` |
| `dns` | `name`, `type` (`A`, `AAAA`, `MX`, `TXT`, `CNAME`, `NS`, `SOA`, `SRV`, `PTR`), `server`, `expect` |
| `imap` | `tls` (`implicit`, `starttls`), `port`, `username`, `password`, `openMailbox` (`on`, `off`), `serverName`, `verifyCertificate`, `lookup` |
| `jmap` | `auth` (`basic`, `bearer`), `port`, `path`, `username`, `password`, `openMailbox`, `serverName`, `followRedirects`, `verifyCertificate`, `lookup` |

- The host of an HTTP request is the address of the host. `serverName` sets the Host header and the TLS name when the
  address is an IP address.
- `okStatus` lists codes and ranges, for example `200-399, 401`.
- `expectText` is searched in the first `probe.http.max_body_kb` kilobytes of the answer. Without it, the body is not
  read and does not count toward the time.
- `headers` is a list of `Name: value` texts (see below).
- `name` of a DNS check defaults to the address of the host. `server` empty: when the address of the host is an IP
  address, the check asks that server (monitoring a DNS server). When the address is a name, the check asks
  `probe.dns.resolver`, or the resolver of the system when that is empty. `expect` is a part of the answer data, for
  example an IP address. A query goes out over UDP and repeats over TCP when the answer is cut off.
- `lookup` (`include`, `exclude`) says whether the time of the name lookup counts in the measured time. See
  [Where the time goes](#where-the-time-goes).
- Sizes: `path` up to 2000 characters, `body` up to 64 KiB, `expectText` up to 1000 characters, up to 30 headers.

## Global settings

All settings can be changed under **Settings**, in the configuration file or with `SPNG_` environment variables.

| Setting | Default | What it does |
| --- | --- | --- |
| `probe.tcp.count` | 5 | Connections per round. |
| `probe.tcp.interval_ms` | 200 | Pause between two connections. |
| `probe.tcp.timeout_ms` | 2000 | Time a connection may take. |
| `probe.tcp.ip_version` | `auto` | IP version of TCP checks. |
| `probe.tcp.source_address` | empty | Source address of TCP checks. |
| `probe.tcp.lookup` | `include` | `include` counts the name lookup in the time of TCP checks, `exclude` leaves it out. |
| `probe.http.count` | 3 | Requests per round. |
| `probe.http.interval_ms` | 1000 | Pause between two requests. |
| `probe.http.timeout_ms` | 5000 | Time a request may take until the end of the header. |
| `probe.http.ok_status` | `200-399` | Accepted status codes. |
| `probe.http.follow_redirects` | 3 | Redirects to follow; 0 judges the redirect itself. |
| `probe.http.verify_certificate` | `on` | Check the certificate of HTTPS endpoints; an invalid one counts as a lost request with the reason. |
| `probe.http.max_body_kb` | 64 | Kilobytes of the answer that are read for `expectText`. |
| `probe.http.user_agent` | `Smokeping-ng/{version}` | The User-Agent of the requests. |
| `probe.http.cert_warn_days` | 14 | Days before expiry from which the row of the check marks the certificate. |
| `probe.http.ip_version` | `auto` | IP version of HTTP checks. |
| `probe.http.source_address` | empty | Source address of HTTP checks. |
| `probe.http.lookup` | `include` | `include` counts the name lookup in the time of HTTP checks, `exclude` leaves it out. |
| `probe.dns.count` | 5 | Queries per round. |
| `probe.dns.interval_ms` | 200 | Pause between two queries. |
| `probe.dns.timeout_ms` | 2000 | Time a query may take. |
| `probe.dns.resolver` | empty | The DNS server for checks on a host name; empty is the system resolver. |
| `probe.dns.ip_version` | `auto` | IP version used to reach the server. |
| `probe.dns.source_address` | empty | Source address of DNS checks. |
| `probe.imap.count` | 3 | Sign-ins per round (1 to 10). |
| `probe.imap.interval_ms` | 1000 | Pause between two sign-ins. |
| `probe.imap.timeout_ms` | 10000 | Time one sign-in may take, connection and TLS included. |
| `probe.imap.port` | 993 | Port of IMAP checks. |
| `probe.imap.tls` | `implicit` | `implicit` starts TLS at once (port 993), `starttls` upgrades a plain connection (port 143). |
| `probe.imap.verify_certificate` | `on` | Check the certificate of the mail server. |
| `probe.imap.ip_version` | `auto` | IP version of IMAP checks. |
| `probe.imap.source_address` | empty | Source address of IMAP checks. |
| `probe.imap.lookup` | `include` | `include` counts the name lookup in the time of IMAP checks, `exclude` leaves it out. |
| `probe.jmap.count` | 3 | Sign-ins per round (1 to 10). |
| `probe.jmap.interval_ms` | 1000 | Pause between two sign-ins. |
| `probe.jmap.timeout_ms` | 10000 | Time one sign-in may take, connection and TLS included. |
| `probe.jmap.port` | 443 | Port of JMAP checks. |
| `probe.jmap.path` | `/.well-known/jmap` | Path of the JMAP session resource. |
| `probe.jmap.verify_certificate` | `on` | Check the certificate of the mail server. |
| `probe.jmap.ip_version` | `auto` | IP version of JMAP checks. |
| `probe.jmap.source_address` | empty | Source address of JMAP checks. |
| `probe.jmap.lookup` | `include` | `include` counts the name lookup in the time of JMAP checks, `exclude` leaves it out. |
| `probe.mail.pause_after_refusal_minutes` | 30 | Minutes an IMAP or JMAP check stops signing in after the server refused a sign-in; 5 to 1440. |
| `target.allowed_networks` | empty | Networks that may be monitored; empty allows every network that is not denied. |
| `target.denied_networks` | loopback, `0.0.0.0/8`, link-local | Networks that are never monitored; they win over the allowed ones. |
| `target.max_packets_per_second` | 100 | Ping packets of all checks together to one address per second; 0 switches the limit off. |
| `target.max_connections_per_second` | 20 | Connections, requests, queries and sign-ins of all checks together to one address per second; 0 switches it off. |
| `target.rate_window_seconds` | 10 | Seconds over which the limits per address are averaged. |
| `check.max_checks` | 10000 | Checks that can be added in all; 0 switches the limit off. |
| `check.max_checks_per_address` | 50 | Checks that can be added for one address; 0 switches the limit off. |
| `api.max_tests_per_minute` | 30 | Tests, traces, port searches, uplink tests and test notifications per account and minute; 0 switches it off. |
| `retention.stage_days` | 30 | Days the breakdown of the time into stages is kept (1 to 365). The total time of every round lives on in the condensed levels. |
| `detect.ports` | `22, 80, 443` | Ports tried when an endpoint is added. |
| `detect.https_ports` | `443, 8443` | Open ports proposed as HTTPS checks. |
| `detect.http_ports` | `80, 8080` | Open ports proposed as HTTP checks. |
| `detect.port_timeout_ms` | 500 | Time a port may take to answer while an endpoint is added. |
| `alerts.default_check_kind` | empty | The kind new alert rules apply to; empty is every kind. |

The ping settings are described in [ping-settings.md](ping-settings.md).

## Presets

The form offers three starting points for web checks. Each fills the fields; change them before you save.

| Preset | Fields |
| --- | --- |
| Website | `GET`, scheme `https`, the global defaults. |
| API endpoint | `GET`, scheme `https`, `okStatus` `200`. |
| MCP server | `POST`, headers `Content-Type: application/json` and `Accept: application/json, text/event-stream`, `okStatus` `200`, `expectText` `"result"` and the body below. |

The body of the MCP preset is the `initialize` request of JSON-RPC. An MCP server that answers it with a result is up:

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"smokeping-ng","version":"1"}}}
```

## Where the time goes

Breakdown of the time exists since version @@VERSION@@.

The time of a check is one number, and one number cannot say whether the name server, the network, the encryption or
the service itself got slower. TCP, HTTP, IMAP and JMAP checks therefore also record **where the time went**, measured
on the same connections as the time itself:

| Stage | What it covers | Which checks have it |
| --- | --- | --- |
| Name lookup (`lookup`) | The name server turns the host name into an address. Missing when the host is an IP address. | TCP, HTTP, IMAP, JMAP |
| Connection (`connect`) | Opening the TCP connection. | TCP, HTTP, IMAP, JMAP |
| TLS handshake (`tls`) | Agreeing on the encryption and checking the certificate. | HTTPS, IMAP, JMAP |
| Greeting (`greeting`) | The banner the server sends first. | IMAP |
| Protocol setup (`setup`) | Capabilities and STARTTLS. | IMAP |
| Sign-in (`login`) | The server accepts or refuses the sign-in. | IMAP, JMAP |
| Server answer (`work`) | From sending the request until the answer header arrives. For IMAP and JMAP it is the opening of the mailbox. | HTTP, IMAP and JMAP with **Open INBOX** |

The stages add up to the time of the check. For every round the server stores the median of each stage over the
requests of the round. Under the graph of a check the panel **Where the time goes** shows one bar with the median of
every stage in the range, and a chart with one column per moment, so a stage that grows shows as a growing colour.
**Test now** in the form of a check shows the same bar for the test round. A satellite sends the stages with its
rounds; a satellite of an older version sends none, and the panel says so.

- **Name lookup in the time.** `lookup` (check) or `probe.<kind>.lookup` (setting) decides whether the lookup counts in
  the time of the check. `include` is how every version before measured. `exclude` leaves the lookup out, so that a
  slow name server does not move the graph of the service behind it; the panel still shows the lookup. Changing it
  moves the line of the graph from that round on. A ping and a DNS check have no lookup of their own to leave out.
- **How long the breakdown is kept.** `retention.stage_days` (default 30). The times of the rounds follow
  `retention.raw_days` and `retention.rollups` as before; only the breakdown is kept for a shorter time. A range
  beyond it shows the graph without the panel and says so.
- A check that has not run since the update has no breakdown yet. A ping and a DNS check have none: the DNS check
  measures the lookup itself.

## Credentials in headers

Header values may carry credentials, for example `Authorization: Bearer ...`. Smokeping-ng encrypts the headers with
the key file named by `security.key_file` (default `secret.key` in the data folder) before it saves them, the same
way it protects the addresses of notification channels. The interface and the API show the value as `••••••`. A
saved value stays as it is until you type a new one; sending the masked line back keeps the saved value.

Headers and body belong to the origin of the check: the same scheme, host name and port. They also go along on the
usual upgrade from `http` (port 80) to `https` (port 443) of the same host. Every other redirect, to another host,
another port or from `https` to `http`, arrives with the User-Agent only, and without the body. The header values therefore stay with the
service you configured them for.

Back up `secret.key` together with the database. A lost key makes the saved headers unreadable; the check then says
so and you enter the headers again.

## Mail sign-in checks

Mail sign-in checks exist since version 0.23.0.

An IMAP or JMAP check signs in to a real mailbox with every request, so its graph shows when signing in grows slower:
a busy server, a slow directory behind it or slow storage. Every sign-in uses a new connection, so the time includes
the connection and the TLS handshake. To tell the network from the mail server, add a TCP check on the same port
next to it: when only the sign-in grows slower, the server is the cause.

- **IMAP** connects with TLS at once (`implicit`, port 993) or with STARTTLS (`starttls`, port 143). A server that
  offers no encryption is refused, and the password is never sent over a plain connection. The check signs in with
  `AUTHENTICATE PLAIN` when the server offers it, otherwise with `LOGIN`. `LOGIN` carries plain ASCII only; a password
  with other characters needs `AUTH=PLAIN` at the server.
- **JMAP** asks for the session resource (`/.well-known/jmap`) over HTTPS, with user name and password (`basic`) or a
  token in the password field (`bearer`). A valid answer is a JMAP session with at least one account.
- **Open INBOX** (`openMailbox`) also opens the mailbox after the sign-in: IMAP `EXAMINE INBOX`, read-only, so no
  message changes its state, and JMAP `Mailbox/get` for the mail account. The time then also shows how fast the
  storage of the server answers.
- The time stops with the server's OK. Logging out comes after it and does not count.
- Use a mailbox of its own for the check. Every sign-in shows up in the logs of the mail server.

**Load and lockout.** With the default of 3 sign-ins per round and a step of 60 seconds a check signs in 4320 times a
day. Set a longer step on the check, for example 300 seconds, for fewer sign-ins. When the server refuses a sign-in,
the round ends at once and the check pauses signing in for `probe.mail.pause_after_refusal_minutes`, so that the
server does not lock the mailbox or block this machine. The row of the check names the end of the pause; saving the
check with a corrected password ends it. A server that reports itself unavailable (`[UNAVAILABLE]`, status 503) does
not pause the check.

**Credentials.** The password is encrypted with the key file before it is saved, like the headers of an HTTP check
(see below). The interface and the API show it as `••••••`; sending the masked value back keeps the saved password,
and a clone keeps it too. The password and the token go only to the host and port of the check: a JMAP redirect or an
`apiUrl` on another host is not followed, and the row of the check says why. Texts of the server in a note are cut to
200 characters, with the password masked.

## Cloning

Cloning exists since version 0.14.0.

**Clone host** on the page of a host asks for an address, a name and a folder. The new host gets a copy of every
check of the source with its step, its switch and its own settings, headers included, and a copy of every alert rule
that names the source host. The copy lands in the folder of the source unless you choose another one; an empty name
becomes the address. Measurements, active alarms, the alarm history and path traces stay with the source.

A DNS check whose own name equals the address of the source, and an HTTP check whose server name equals it, ask for
the new address in the copy. Every other value stays as it is.

**Clone** in the menu **…** of a check opens the form with the values of that check. Choose the host the copy belongs to,
change what differs and save. Saved header values stay masked; the server takes them from the source when it saves
the copy, and the test button uses them too.

## Protection of targets

Smokeping-ng sends traffic to the addresses you give it. These limits keep it a measuring tool, also when someone
gets hold of an account: it cannot be turned against the networks behind it or used to flood a host. Every answer
returns to Smokeping-ng itself and the source address is always one of this machine, so a check carries no more
traffic than this machine sends. The denied networks, the limits per address and the limits on checks and tests
exist since version 0.24.0.

**Networks.** `target.allowed_networks` and `target.denied_networks` apply to every check: a ping and a trace to the
address of the host before the first packet, every other kind to every connection it makes, to every redirect and to
every new name lookup, always on the address that is actually used. A denied network wins over an allowed one. The
default of `target.denied_networks` keeps checks away from this machine (`127.0.0.0/8`, `::1/128`, `0.0.0.0/8`,
`::/128`) and from link-local addresses (`169.254.0.0/16`, `fe80::/10`), where cloud servers answer with their
metadata. Private networks such as `10.0.0.0/8` stay allowed; add them to `target.denied_networks` when Smokeping-ng
runs next to services it must not reach. A check outside the networks leaves a gap with a note that names the address
and the setting. Adding a host, the import and the test button follow the same rules.

**Load per address.** All checks together send at most `target.max_packets_per_second` ping packets (default 100) and
`target.max_connections_per_second` connections, requests, DNS queries and sign-ins (default 20) to one address,
averaged over `target.rate_window_seconds` (default 10). A round takes its count from the budget of the address
before it starts. A round that finds too little is skipped: the graph shows a gap, the row of the check names the
address and the setting, and the next round tries again. Test rounds count too. A single check stays far below the
defaults; the limits come into play when many checks point at the same address.

**Number of checks.** `check.max_checks` (default 10000) limits the checks that can be added in all,
`check.max_checks_per_address` (default 50) those for one address over all hosts that share it. Adding a check or a
host, cloning and the import answer with a readable message when a limit is reached. The rows for places and the
copies a folder hands to its hosts do not count.

**Tests on demand.** Test rounds, traces, the search for open ports, uplink tests and test notifications share a budget
of `api.max_tests_per_minute` per account (default 30). Beyond it the server answers with status 429, the time to wait
and the name of the setting.

**Mail sign-ins.** After a refused sign-in a mail check pauses for `probe.mail.pause_after_refusal_minutes`, at least
5 minutes, so that a check cannot be used to try passwords against a mail server.

Every limit is a setting with a value of 0 to switch it off, except the pause of mail checks. Satellites receive the
networks and the limits per address from the server and apply them to their own rounds.

## Alarms

Alert rules have a kind: empty for every check, or `icmp`, `tcp`, `http`, `dns`. Rules that existed before the update
keep looking at ping checks only, so no existing rule fires on a new check until you set it up. The message of a
rule names the check for every kind except ping, for example `Loss on "router / HTTPS /health" is 100 %.` See
[alerts.md](alerts.md).

The expiry date of a certificate is shown in the row of the check and does not raise an alarm.

## API

| Method and path | What it does |
| --- | --- |
| `POST /api/v1/targets/{id}/checks` | Add a check: `{"kind": "tcp", "stepSeconds": 0, "settings": {"port": 22}}`. Add `copyFrom` with the number of a check of the same kind to keep its saved header values in a copy. |
| `POST /api/v1/targets/{id}/clone` | Clone a host: `{"address": "192.0.2.9", "name": "", "parentId": 4}`; `name` and `parentId` are optional. The answer holds `target`, `checks` and `rules`. |
| `PATCH /api/v1/checks/{id}` | Change `stepSeconds`, `enabled` or `settings`; `settings` replaces all own settings. |
| `DELETE /api/v1/checks/{id}` | Move a check to the [trash](trash.md). |
| `GET /api/v1/checks/{id}/stages?from=&to=&max_points=` | Where the time of a check went over a range: `stages` (the ones that occur, in order), `median` (milliseconds per stage), `rounds`, `points` (mean per stage and moment), `bucketSeconds` and `keepDays`. |
| `POST /api/v1/checks/test` | Measure one round without saving: `{"targetId": 2, "kind": "tcp", "settings": {"port": 22}}`. Add `checkId` to keep the saved headers of a check. The answer holds `sent`, `rtts`, `lossPercent`, `note`, `certExpires` and, for TCP, HTTP, IMAP and JMAP, `stages`. |
| `GET /api/v1/targets/{id}/series?check=` | The values of one check; without `check` the first active check answers. |

`GET /api/v1/targets` lists `label`, `note` (the reason of the latest lost request) and `certExpires` per check.
Errors name the key and the next step, for example "Use a port from 1 to 65535."
