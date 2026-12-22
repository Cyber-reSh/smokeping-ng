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
| `pop3`, `smtp`, `ftp` (Sign-in, FTPS included) | The time from the start of the connection, TLS included, to the answer of the server to the sign-in. | Connection or TLS error, invalid certificate, timeout, refused sign-in. |
| `ssh`, `sftp` | The time from the start of the connection to the answer of the server to the sign-in. SFTP also opens the SFTP subsystem and waits for the version of the server. | Connection error, timeout, an answer that is no SSH, a changed host key, a refused sign-in. |
| `redis`, `postgres`, `mysql`, `ldap` | The time from the start of the connection to the answer of the server to the sign-in. | Connection or TLS error, invalid certificate, timeout, refused sign-in. |
| `ntp` | The time from sending the request to the answer of the server. | No answer, an answer that does not belong to the request, a server without a time source or above the highest stratum, a kiss code. |
| `tls` | The time from the start of the connection to the end of the TLS handshake. | Connection error, timeout, invalid certificate, a TLS version older than the setting, a server that refuses STARTTLS. |
| `socket` | The time from the start of the connection (TCP) or the datagram (UDP) to an answer that holds the expected text. | Connection error, timeout, an answer without the expected text. |

IMAP, JMAP, POP3, SMTP, FTP, SSH, SFTP, Redis, PostgreSQL, MySQL and LDAP checks go as far as you choose: until the server is **ready**, until a **sign-in with
the credentials of the check** works, or until the server **refuses wrong credentials**. See
[Sign-in checks](#sign-in-checks-and-their-depth).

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

The form is built in sections: where the check connects, the sign-in, the request, what counts as a good answer and how
it is measured. The section **Measuring** (the step, the number per round, the IP version and the like) is closed
while a check is added, because its defaults fit most checks.

For a service that has more than one question to ask, the form offers a **ladder** of checks, since version 0.39.0: ping, port open,
server ready, sign-in works and wrong sign-in is refused (the last three for the sign-in kinds), or ping, port open
and the request for a website. Tick the rungs and press **Add 5 checks**; every rung becomes a check of its own with its
own graph and alarm, so a drop shows where the time gets lost. Only the check the form always created is ticked at first.
Ready and wrong sign-in carry no password, and a wrong sign-in gets the shortest step the setting
`probe.login.reject_min_interval_seconds` allows. When a later rung is refused, the ones before it stay and the message
says how many were added.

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
| `http` | `scheme` (`http`, `https`), `port`, `path`, `method` (`GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`), `body`, `bodyType` (`raw`, `json`, `form`), `headers`, `serverName`, `okStatus`, `expectText`, `expectRegex`, `expectJson`, `expectHeader`, `followRedirects`, `httpVersion` (`1.1`, `2`), `verifyCertificate` (`on`, `off`), `lookup` |
| `dns` | `name`, `type` (`A`, `AAAA`, `MX`, `TXT`, `CNAME`, `NS`, `SOA`, `SRV`, `PTR`), `server`, `expect` |
| `imap` | `tls` (`implicit`, `starttls`), `port`, `username`, `password`, `openMailbox` (`on`, `off`), `serverName`, `verifyCertificate`, `lookup`, `depth`, `rejectWith`, `invalidUsername` |
| `jmap` | `auth` (`basic`, `bearer`), `port`, `path`, `username`, `password`, `openMailbox`, `serverName`, `followRedirects`, `verifyCertificate`, `lookup`, `depth`, `rejectWith`, `invalidUsername` |
| `pop3`, `ftp` | `tls` (`implicit`, `starttls`, `none`), `port`, `username`, `password`, `openMailbox` (POP3 `STAT`, FTP `PWD`), `serverName`, `verifyCertificate`, `lookup`, `depth`, `rejectWith`, `invalidUsername` |
| `smtp` | `tls` (`implicit`, `starttls`, `none`), `port`, `username`, `password`, `serverName`, `verifyCertificate`, `lookup`, `depth`, `rejectWith`, `invalidUsername` |
| `ssh`, `sftp` | `auth` (`password`, `keyboard`, `both`), `port`, `hostKey` (a fingerprint such as `SHA256:…`), `username`, `password`, `openMailbox` (SFTP only: ask for the start folder), `lookup`, `depth`, `rejectWith`, `invalidUsername` |
| `redis` | `tls` (`implicit`, `none`), `port`, `username`, `password`, `openMailbox` (`PING`), `serverName`, `verifyCertificate`, `lookup`, `depth`, `rejectWith`, `invalidUsername` |
| `postgres`, `mysql` | `tls` (`starttls`, `none`), `port`, `database`, `username`, `password`, `openMailbox` (`SELECT 1`), `serverName`, `verifyCertificate`, `lookup`, `depth` (MySQL: `login` or `reject`), `rejectWith`, `invalidUsername` |
| `ldap` | `tls` (`implicit`, `starttls`, `none`), `port`, `username` (the name of the bind), `password`, `openMailbox`, `serverName`, `verifyCertificate`, `lookup`, `depth`, `rejectWith`, `invalidUsername` |
| `ntp` | `port`, `maxStratum` (1 to 15), `lookup` |
| `tls` | `port`, `starttls` (`none`, `smtp`, `imap`, `pop3`, `ftp`), `serverName`, `minVersion` (`1.0`, `1.1`, `1.2`, `1.3`), `alpn` (names separated by commas), `verifyCertificate`, `lookup` |
| `socket` | `protocol` (`tcp`, `udp`), `port` (required), `send`, `expect`, `lookup` |

- The host of an HTTP request is the address of the host. `serverName` sets the Host header and the TLS name when the
  address is an IP address.
- `okStatus` lists codes and ranges, for example `200-399, 401`.
- `expectText` is searched in the first `probe.http.max_body_kb` kilobytes of the answer. Without it, the body is not
  read and does not count toward the time.
- `headers` is a list of `Name: value` texts (see below).
- The request, the answer and the other API checks are described under [API checks](#api-checks).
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
| `probe.http.max_body_kb` | 64 | Kilobytes of the answer that are read for `expectText`, `expectRegex` and `expectJson`. |
| `probe.http.user_agent` | `Smokeping-ng/{version}` | The User-Agent of the requests. |
| `probe.http.version` | `1.1` | The HTTP version of the requests: `1.1` (what every earlier version spoke) or `2` (https only). A check can choose its own. |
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
| `probe.pop3.count` | 3 | Sign-ins per round (1 to 10). |
| `probe.pop3.interval_ms` | 1000 | Pause between two sign-ins. |
| `probe.pop3.timeout_ms` | 10000 | Time one sign-in may take, connection and TLS included. |
| `probe.pop3.port` | 995 | Port of POP3 checks. |
| `probe.pop3.tls` | `implicit` | `implicit` starts TLS at once (port 995), `starttls` upgrades with STLS (port 110), `none` sends no encryption and is allowed only when no password is sent. |
| `probe.pop3.verify_certificate` | `on` | Check the certificate of the server. |
| `probe.pop3.ip_version` | `auto` | IP version of POP3 checks. |
| `probe.pop3.source_address` | empty | Source address of POP3 checks. |
| `probe.pop3.lookup` | `include` | `include` counts the name lookup in the time of POP3 checks, `exclude` leaves it out. |
| `probe.smtp.count` | 3 | Sign-ins per round (1 to 10). |
| `probe.smtp.interval_ms` | 1000 | Pause between two sign-ins. |
| `probe.smtp.timeout_ms` | 10000 | Time one sign-in may take, connection and TLS included. |
| `probe.smtp.port` | 587 | Port of SMTP checks. |
| `probe.smtp.tls` | `starttls` | `implicit` starts TLS at once (port 465), `starttls` upgrades with STARTTLS (ports 587 and 25), `none` is allowed only when no password is sent. |
| `probe.smtp.verify_certificate` | `on` | Check the certificate of the server. |
| `probe.smtp.ip_version` | `auto` | IP version of SMTP checks. |
| `probe.smtp.source_address` | empty | Source address of SMTP checks. |
| `probe.smtp.lookup` | `include` | `include` counts the name lookup in the time of SMTP checks, `exclude` leaves it out. |
| `probe.smtp.ehlo_name` | `smokeping-ng.invalid` | The name an SMTP check gives in its greeting (EHLO). |
| `probe.ftp.count` | 3 | Sign-ins per round (1 to 10). |
| `probe.ftp.interval_ms` | 1000 | Pause between two sign-ins. |
| `probe.ftp.timeout_ms` | 10000 | Time one sign-in may take, connection and TLS included. |
| `probe.ftp.port` | 21 | Port of FTP checks. |
| `probe.ftp.tls` | `starttls` | `implicit` starts TLS at once (FTPS, port 990), `starttls` upgrades with AUTH TLS (port 21), `none` is allowed only when no password is sent. |
| `probe.ftp.verify_certificate` | `on` | Check the certificate of the server. |
| `probe.ftp.ip_version` | `auto` | IP version of FTP checks. |
| `probe.ftp.source_address` | empty | Source address of FTP checks. |
| `probe.ftp.lookup` | `include` | `include` counts the name lookup in the time of FTP checks, `exclude` leaves it out. |
| `probe.ssh.count` | 3 | Sign-ins per round (1 to 10). |
| `probe.ssh.interval_ms` | 1000 | Pause between two sign-ins. |
| `probe.ssh.timeout_ms` | 10000 | Time one sign-in may take, connection included. |
| `probe.ssh.port` | 22 | Port of SSH checks. |
| `probe.ssh.auth` | `password` | `password`, `keyboard` (keyboard-interactive) or `both`. |
| `probe.ssh.ip_version` | `auto` | IP version of SSH checks. |
| `probe.ssh.source_address` | empty | Source address of SSH checks. |
| `probe.ssh.lookup` | `include` | `include` counts the name lookup in the time of SSH checks, `exclude` leaves it out. |
| `probe.sftp.count` | 3 | Sign-ins per round (1 to 10). |
| `probe.sftp.interval_ms` | 1000 | Pause between two sign-ins. |
| `probe.sftp.timeout_ms` | 10000 | Time one sign-in may take, connection included. |
| `probe.sftp.port` | 22 | Port of SFTP checks. |
| `probe.sftp.auth` | `password` | `password`, `keyboard` (keyboard-interactive) or `both`. |
| `probe.sftp.ip_version` | `auto` | IP version of SFTP checks. |
| `probe.sftp.source_address` | empty | Source address of SFTP checks. |
| `probe.sftp.lookup` | `include` | `include` counts the name lookup in the time of SFTP checks, `exclude` leaves it out. |
| `probe.redis.count` | 3 | Sign-ins per round (1 to 10). |
| `probe.redis.interval_ms` | 1000 | Pause between two sign-ins. |
| `probe.redis.timeout_ms` | 10000 | Time one sign-in may take, connection included. |
| `probe.redis.port` | 6379 | Port of Redis checks. |
| `probe.redis.tls` | `implicit` | TLS mode of the checks. |
| `probe.redis.ip_version` | `auto` | IP version of Redis checks. |
| `probe.redis.source_address` | empty | Source address of Redis checks. |
| `probe.redis.verify_certificate` | `on` | Check the certificate of the server. |
| `probe.redis.lookup` | `include` | `include` counts the name lookup in the time of Redis checks, `exclude` leaves it out. |
| `probe.postgres.count` | 3 | Sign-ins per round (1 to 10). |
| `probe.postgres.interval_ms` | 1000 | Pause between two sign-ins. |
| `probe.postgres.timeout_ms` | 10000 | Time one sign-in may take, connection included. |
| `probe.postgres.port` | 5432 | Port of PostgreSQL checks. |
| `probe.postgres.tls` | `starttls` | TLS mode of the checks. |
| `probe.postgres.database` | empty | The database a check opens after the sign-in. Empty: the user name for PostgreSQL, none for MySQL. |
| `probe.postgres.legacy_login` | `off` | `on` lets checks answer the outdated md5 password (MD5). `off` refuses it before a password is sent. |
| `probe.postgres.ip_version` | `auto` | IP version of PostgreSQL checks. |
| `probe.postgres.source_address` | empty | Source address of PostgreSQL checks. |
| `probe.postgres.verify_certificate` | `on` | Check the certificate of the server. |
| `probe.postgres.lookup` | `include` | `include` counts the name lookup in the time of PostgreSQL checks, `exclude` leaves it out. |
| `probe.mysql.count` | 3 | Sign-ins per round (1 to 10). |
| `probe.mysql.interval_ms` | 1000 | Pause between two sign-ins. |
| `probe.mysql.timeout_ms` | 10000 | Time one sign-in may take, connection included. |
| `probe.mysql.port` | 3306 | Port of MySQL checks. |
| `probe.mysql.tls` | `starttls` | TLS mode of the checks. |
| `probe.mysql.database` | empty | The database a check opens after the sign-in. Empty: the user name for PostgreSQL, none for MySQL. |
| `probe.mysql.legacy_login` | `off` | `on` lets checks answer `mysql_native_password` (SHA-1). `off` refuses it before a password is sent. |
| `probe.mysql.ip_version` | `auto` | IP version of MySQL checks. |
| `probe.mysql.source_address` | empty | Source address of MySQL checks. |
| `probe.mysql.verify_certificate` | `on` | Check the certificate of the server. |
| `probe.mysql.lookup` | `include` | `include` counts the name lookup in the time of MySQL checks, `exclude` leaves it out. |
| `probe.ldap.count` | 3 | Sign-ins per round (1 to 10). |
| `probe.ldap.interval_ms` | 1000 | Pause between two sign-ins. |
| `probe.ldap.timeout_ms` | 10000 | Time one sign-in may take, connection included. |
| `probe.ldap.port` | 389 | Port of LDAP checks. |
| `probe.ldap.tls` | `starttls` | TLS mode of the checks. |
| `probe.ldap.ip_version` | `auto` | IP version of LDAP checks. |
| `probe.ldap.source_address` | empty | Source address of LDAP checks. |
| `probe.ldap.verify_certificate` | `on` | Check the certificate of the server. |
| `probe.ldap.lookup` | `include` | `include` counts the name lookup in the time of LDAP checks, `exclude` leaves it out. |
| `probe.ntp.count` | 3 | Requests per round (1 to 10). |
| `probe.ntp.interval_ms` | 1000 | Pause between two requests. Public time servers answer a client that asks more often with a kiss code. |
| `probe.ntp.timeout_ms` | 3000 | Time one request may take. |
| `probe.ntp.port` | 123 | UDP port of NTP checks. |
| `probe.ntp.max_stratum` | 15 | The highest stratum a server may have (1 to 15). |
| `probe.ntp.ip_version` | `auto` | IP version of NTP checks. |
| `probe.ntp.source_address` | empty | Source address of NTP checks. |
| `probe.ntp.lookup` | `include` | `include` counts the name lookup in the time of NTP checks, `exclude` leaves it out. |
| `probe.tls.count` | 3 | Handshakes per round (1 to 20). |
| `probe.tls.interval_ms` | 500 | Pause between two handshakes. |
| `probe.tls.timeout_ms` | 5000 | Time one handshake may take. |
| `probe.tls.port` | 443 | Port of TLS checks. |
| `probe.tls.min_version` | `1.2` | Oldest TLS version a check accepts: `1.0`, `1.1`, `1.2` or `1.3`. |
| `probe.tls.verify_certificate` | `on` | Check the certificate of the server. |
| `probe.tls.ip_version` | `auto` | IP version of TLS checks. |
| `probe.tls.source_address` | empty | Source address of TLS checks. |
| `probe.tls.lookup` | `include` | `include` counts the name lookup in the time of TLS checks, `exclude` leaves it out. |
| `probe.socket.count` | 3 | Exchanges per round (1 to 20). |
| `probe.socket.interval_ms` | 500 | Pause between two exchanges. |
| `probe.socket.timeout_ms` | 3000 | Time one exchange may take. |
| `probe.socket.max_read_kb` | 64 | How much of an answer a socket check reads while it looks for the expected text (1 to 4096). |
| `probe.socket.ip_version` | `auto` | IP version of socket checks. |
| `probe.socket.source_address` | empty | Source address of socket checks. |
| `probe.socket.lookup` | `include` | `include` counts the name lookup in the time of socket checks, `exclude` leaves it out. |
| `probe.login.reject_with` | `unknown_user` | How a check of the depth `reject` chooses wrong credentials: `unknown_user` or `wrong_password`. |
| `probe.login.invalid_username` | `smokeping-ng-probe` | The user name `unknown_user` signs in as. |
| `probe.login.reject_count` | 1 | Wrong sign-ins per round of a check of the depth `reject` (1 to 5). |
| `probe.login.reject_min_interval_seconds` | 300 | The shortest time between two rounds of such a check, and so its shortest step; 0 switches the limit off. |
| `probe.mail.pause_after_refusal_minutes` | 30 | Minutes a sign-in check with the credentials of the check stops signing in after the server refused a sign-in; 5 to 1440. |
| `target.allowed_networks` | empty | Networks that may be monitored; empty allows every network that is not denied. |
| `target.denied_networks` | loopback, `0.0.0.0/8`, link-local | Networks that are never monitored; they win over the allowed ones. |
| `target.max_packets_per_second` | 100 | Ping packets of all checks together to one address per second; 0 switches the limit off. |
| `target.max_connections_per_second` | 20 | Connections, requests, queries and sign-ins of all checks together to one address per second; 0 switches it off. |
| `target.dns_cache_seconds` | 300 | How long the address of a named host is remembered for these two limits. The checks themselves still ask the name server, so the lookup time they measure stays true. 0 asks before every round. |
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

Breakdown of the time exists since version 0.36.0.

The time of a check is one number, and one number cannot say whether the name server, the network, the encryption or
the service itself got slower. TCP, HTTP and every sign-in check therefore also record **where the time went**, measured
on the same connections as the time itself:

| Stage | What it covers | Which checks have it |
| --- | --- | --- |
| Name lookup (`lookup`) | The name server turns the host name into an address. Missing when the host is an IP address. | TCP, HTTP and every sign-in check |
| Connection (`connect`) | Opening the TCP connection. | TCP, HTTP and every sign-in check |
| TLS handshake (`tls`) | Agreeing on the encryption and checking the certificate. | HTTPS and every sign-in check |
| Greeting (`greeting`) | The banner the server sends first. | IMAP, POP3, SMTP, FTP, SSH, SFTP, MySQL, TLS with STARTTLS, socket checks that wait for a banner |
| Protocol setup (`setup`) | Capabilities, EHLO, the command that starts TLS (STARTTLS, STLS, AUTH TLS) and the key exchange of SSH. | IMAP, POP3, SMTP, FTP, SSH, SFTP, TLS with STARTTLS |
| Sign-in (`login`) | The server accepts or refuses the sign-in. | Every sign-in check at the depth `login` or `reject` |
| Server answer (`work`) | From sending the request until the answer header arrives. For the sign-in checks it is the step after the sign-in (**Open INBOX**, `STAT`, `PWD`, `PING`, `SELECT 1`, reading the root of a directory); for an NTP check the whole round trip; for SFTP the start of the subsystem; for a socket check the wait for the answer. | HTTP, sign-in checks with a step after the sign-in, SFTP, socket checks that send a text |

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

An IMAP or JMAP check (like the checks for POP3, SMTP and FTP) signs in to a real mailbox with every request, so its graph shows when signing in grows slower:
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

## Sign-in checks and their depth

Checks for POP3, SMTP and FTP, and the depths of all sign-in checks, exist since version 0.37.0.

A sign-in check does not ask whether signing in works. It measures **how long the server needs**, and that holds for
a wrong sign-in as well: a server that takes three seconds to refuse a wrong password shows a problem with its
directory or its storage before a real user notices. A check therefore has a **depth** (`depth`):

| Depth | What the check does | What its time covers | Needs |
| --- | --- | --- | --- |
| `ready` | Connects, starts TLS, reads the greeting and the capabilities. Sends no user name and no password. | Connection up to the moment the server is ready for a sign-in. | Nothing. |
| `login` (default, and what every check was before) | Signs in with the credentials of the check. | Connection up to the answer of the server to the sign-in. | User name and password. |
| `reject` | Signs in with credentials that must fail. | Connection up to the refusal of the server. | Nothing; **wrong password** (`rejectWith`) needs the user name of the check. |

Together they form a ladder of rising depth: a ping, a TCP check on the port, a check at the depth `ready`, a check at
the depth `login` and a check at the depth `reject`. Every rung is a check of its own with its own step, its own
graph and its own alarm, so a drop shows the rung where the time gets lost: ping and port are fine, the server is
ready quickly, only the sign-in takes long.

- **Wrong credentials.** By default (`unknown_user`) the check signs in as a user that does not exist
  (`probe.login.invalid_username`, or `invalidUsername` on the check) with a new random password every time, so no
  real account is touched. `wrong_password` signs in as the user of the check with a wrong password; that counts as a
  failed login for that user, and a server may lock the account after a few. The real password never goes to the
  server in a check at the depth `reject`.
- **What counts as lost.** A refusal is the result the check measures, so it counts as an answer. A server that
  **accepts** the wrong credentials makes the round lost, with the note "The server accepted the sign-in of …, which
  should have failed."
- **Careful with the server.** Every round of a `reject` check is a failed login in the log of the server, and a
  server or a tool such as fail2ban may block this machine after a few. Such a check signs in once per round
  (`probe.login.reject_count`), and its step must be at least `probe.login.reject_min_interval_seconds` (300 seconds by
  default; saving a shorter step is refused with the limit named). **Test now** keeps the same limit on its own, so a second test within it waits, and a test does not hold back the first round of the saved check.
  Allow the address of Smokeping-ng in the protection of the server when it starts to block.
- **Without encryption.** The TLS mode `none` exists for POP3, SMTP and FTP and is allowed only when no secret is
  sent: the depth `ready`, or `reject` as an unknown user. A check that would send a password over a connection
  without encryption is refused before it connects, and so is a STARTTLS that the server does not offer.
- **POP3** (`STLS`, `USER` and `PASS`), **SMTP** (`STARTTLS`, `AUTH PLAIN` or `AUTH LOGIN`; no mail is sent) and
  **FTP** (`AUTH TLS` or TLS at once, `USER` and `PASS`; no file is transferred). FTPS is FTP with the TLS mode
  `implicit` (port 990) or `starttls`. **Open INBOX** is `STAT` for POP3 and `PWD` for FTP, the step after the
  sign-in.
- The pause after a refusal (`probe.mail.pause_after_refusal_minutes`) applies to the depth `login` only: there a
  refusal means that the credentials of the check are wrong.

### SSH and SFTP

Checks for SSH and SFTP exist since version 0.38.0. They have the same three depths. The connection is
encrypted by the protocol itself, so there is no TLS mode and no certificate.

- **`ready`** goes as far as the key exchange, reads the host key of the server and stops: no user name and no
  password are sent. The stages are the connection, the greeting (the identification string of the server), the setup
  (the key exchange). It is the cheapest way to see that `sshd` answers.
- **`login`** signs in with the user name and the password of the check. The method is `auth`
  (`probe.ssh.auth`, `probe.sftp.auth`): `password` offers the password method, `keyboard` offers keyboard-interactive,
  which some servers use instead, `both` offers both, and a server that refuses then counts two failed logins. SFTP
  then opens the subsystem and waits for the version of the server (stage **SFTP start**); with **Ask for the start
  folder** (`openMailbox`) it also asks for the path of the start folder.
- **`reject`** signs in as an unknown user or with a wrong password and measures the time until the refusal, as
  described above. A server often delays a refusal on purpose; that delay is the result.
- **Host key.** `hostKey` holds the fingerprint the server must have, as `ssh-keygen -l` prints it (`SHA256:…`).
  With a different key the round is lost with the note that the host key changed, and no password is sent. Without a
  fingerprint any key is accepted. Keys for signing in are not supported; the checks sign in with a password.

### Redis, PostgreSQL, MySQL and LDAP

Checks for Redis (`redis`), PostgreSQL (`postgres`), MySQL and MariaDB (`mysql`) and LDAP (`ldap`) exist since version
0.40.0. They measure how long the server needs for a sign-in and for the refusal of a wrong one. They work like the
other sign-in checks: the depths `ready`, `login` and `reject`, the credentials sealed in the database, the time per stage,
the wrong credentials of `probe.login.*`, the pause after a refusal and the rule that no password goes over a
connection without encryption. The clients are written for this program, so every stage is measured at the moment it
ends. They need no library.

| Kind | Port | TLS modes (`tls`) | After the sign-in (`openMailbox`) |
| --- | --- | --- | --- |
| `redis` | 6379 | `implicit` (the default), `none`. Redis has no STARTTLS. | `PING` |
| `postgres` | 5432 | `starttls` (the default: the server is asked for TLS with the request of the protocol), `none` | `SELECT 1` |
| `mysql` | 3306 | `starttls` (the default: TLS is agreed in the handshake), `none` | `SELECT 1` |
| `ldap` | 389 | `starttls` (the default), `implicit` (LDAPS, usually port 636), `none` | reads the root entry of the directory |

- **`ready`** goes as far as the server is ready for a sign-in and sends no password. Redis asks `PING` (an answer
  `NOAUTH` also shows a server that waits for a sign-in). PostgreSQL agrees on TLS, sends the start-up message and
  stops when the server asks for the password; the start-up message holds a user name, which is the name of the check or
  else `probe.login.invalid_username`, and the server may log that the connection ended during the sign-in. LDAP starts
  TLS and reads the root entry of the directory without a bind. **MySQL has no depth `ready`**: a MySQL server counts a
  connection that ends before the sign-in as a connection error and blocks the machine after `max_connect_errors` of
  them (100 by default). A check that stops early would block itself after a day. The form hides the depth for MySQL,
  its ladder starts every rung with a sign-in (and has no rung for the open port), and the API refuses it with that reason.
- **`login`** signs in with the user name and the password of the check and measures the time until the server
  accepts. The stage **Sign-in** covers everything the protocol needs for it: for PostgreSQL the whole exchange up to the
  message that the server is ready for queries, for MySQL the handshake with the answer to the challenge of the server.
  The methods are those the server asks for: PostgreSQL `scram-sha-256` and plain password, MySQL
  `caching_sha2_password` (also after a switch of the method by the server). The password goes over TLS only; a MySQL server without TLS makes the round lost with the note that no password was sent. **Run a query after the sign-in** (`openMailbox`) adds the stage
  **After sign-in**.
- **`reject`** signs in as an unknown user or with a wrong password and measures the time until the refusal. A refusal
  is the expected result: Redis `WRONGPASS`, PostgreSQL `28P01` or `28000`, MySQL 1045, LDAP `invalidCredentials`. An error
  that is no refusal of the credentials (the server has no entry for this address, a missing database, too many
  connections) makes the round lost and the note names it.
- **Old sign-in methods.** The PostgreSQL `md5` password and the MySQL `mysql_native_password` rest on MD5 and SHA-1,
  which are no longer safe. Checks refuse them by default (`probe.postgres.legacy_login`, `probe.mysql.legacy_login`
  and the field *Old sign-in method* of a check): the round is lost, no password is sent, and the note says how to move
  the user to `scram-sha-256` (`password_encryption`, `pg_hba.conf`) or to `caching_sha2_password`. A MySQL server whose
  default is the old method still serves a user with the modern one: the check answers the modern way from the start.
  MariaDB has no `caching_sha2_password`, so its checks need the setting `on`. At the depth `ready` the setting makes no
  difference, because no password is sent.
- **PostgreSQL and MySQL** open the database `database` (`probe.postgres.database`, `probe.mysql.database`). PostgreSQL
  without a name opens the database named like the user; MySQL without a name opens none.
- **Redis** signs in with `AUTH password`, or `AUTH user password` when the check has a user name (Redis 6 and later). A
  server without a password refuses the sign-in with a note, because there is nothing to measure at the depth `login`.
- **LDAP** signs in with a simple bind: the user name of the check is the name of the bind, usually a DN such as
  `uid=probe,ou=people,dc=example,dc=org`. A bind with an empty password counts as anonymous at most servers and would
  succeed, so the depth `login` demands a password. At the depth `reject` with `unknown_user` the name keeps the shape
  of the real one: the first value of the DN is replaced (`uid=smokeping-ng-probe,ou=people,…`), `user@example.org`
  becomes `smokeping-ng-probe@example.org`, `DOMAIN\user` becomes `DOMAIN\smokeping-ng-probe`. A name of another shape
  would be refused with "invalid DN" and not with the answer of a wrong sign-in.
- The stages are the lookup, the connection, **TLS handshake** (also the one after STARTTLS), **Protocol setup**
  (PostgreSQL: the request for TLS; LDAP: StartTLS and the first read of the directory), **Sign-in** and **After
  sign-in**.

### NTP checks

An NTP check (`ntp`) exists since version 0.40.0. It sends the request of an NTP client over UDP (version 4) and
measures the time until the answer arrives. It sets no clock and changes nothing on the server.

- The time is the time of the round trip of the request. It does not show how far a clock is off, because the clock of
  this machine is not the reference.
- A round is lost when no answer arrives, the answer does not belong to the request (every request carries a random
  time that the server must send back), the answer is cut off, the server is not synchronised (stratum 0 or 16, or the
  alarm flag of the leap indicator), or its stratum is above `maxStratum` (`probe.ntp.max_stratum`, 15). A server that
  sends a kiss code (`RATE`, `DENY`, `RSTR`) asks the client to stop: the round ends with the note and the remaining
  requests of the round are not sent.
- Public servers allow a client a request about every few seconds. The default of three requests a second apart per
  round is gentle; a short step for a check against a public pool can lead to `RATE` answers.
- Stages: the lookup and **Server answer** (the whole round trip).

### TLS checks

A TLS check (`tls`) measures the handshake and watches the certificate. It connects, runs the handshake and closes the
connection. The stages are the lookup, the connection and the **TLS handshake**; with `starttls` set to `smtp`,
`imap`, `pop3` or `ftp` the check first talks the protocol up to the command that starts TLS (greeting and setup
stages). It never signs in.

- `minVersion` (`probe.tls.min_version`, 1.2) is the oldest version the check accepts; a server that speaks only an
  older one counts as lost with the reason. `alpn` offers protocols in the handshake, for example `h2, http/1.1`.
- The end of the certificate shows on the card of the check like the one of an HTTPS check; `verifyCertificate`
  decides whether an invalid certificate counts as lost.
- The port is `probe.tls.port` (443) unless the check has its own.

### Socket checks

A socket check (`socket`) sends bytes to a port and waits for an answer: a request to a service that no other kind
speaks, such as a Redis `PING`, a game server query or an SNMP datagram.

- `protocol` is `tcp` or `udp`. `send` is the text sent after the connection; `expect` is the text the answer must
  contain. Write special characters as `\r`, `\n`, `\t`, `\\` and `\xNN` (a byte in hexadecimal), for example
  `PING\r\n` and `+PONG`. The text is at most 4096 bytes.
- A TCP check without `send` waits for the greeting of the server and looks for `expect` in it; without both it measures
  the connection only, like a TCP check. A UDP check needs `send`, because a UDP server answers only to a datagram.
- The check reads at most `probe.socket.max_read_kb` (64) of the answer while it looks for the text. A wrong answer
  counts as lost and the note shows how it starts.

## API checks

An HTTP check is also an API client, since version 0.39.0: any method, any port, any scheme, headers, a body and a
description of the answer it must get. It measures the time to the end of the answer header, as before, and shows where
the time goes (lookup, connection, TLS, wait for the server).

**The request.**
- `method` is `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE` or `OPTIONS`. A body goes with `POST`, `PUT`, `PATCH` and
  `DELETE`; with another method the check is refused with that list.
- `path` holds the path and the query (`/v1/items?page=2`). The form shows the query as a table of parameters and
  writes the encoded text into the path.
- `headers` are `Name: value` lines; the form shows them as a table and offers helpers for a Bearer token, Basic
  authorization and an API key in a header. Saved values are sealed and shown as `••••••` (see [Credentials in headers](#credentials-in-headers)).
- `bodyType` is `raw` (as typed), `json` (must be valid JSON) or `form`. Unless a `Content-Type` header is set, `json`
  sends `application/json` and `form` sends `application/x-www-form-urlencoded`.
- `scheme`, `port` and `serverName` choose the endpoint; `httpVersion` `2` speaks HTTP/2 over TLS (the check is lost
  with the reason when the scheme is `http`).

**A good answer.** All the ticked demands must hold; the first that fails is the reason of the lost request.
- `okStatus` is the list of accepted status codes.
- `expectText` is a text the first `probe.http.max_body_kb` kilobytes of the body must contain; `expectRegex` is a
  regular expression (syntax of Go, RE2) the same part must match.
- `expectJson` is a list of checks on a JSON answer, one per line: `data.status` (the field exists) or `data.status=ok`
  (the field has this value). A path has names and positions of a list separated by dots or in brackets:
  `items[0].name`. Numbers, `true`, `false` and `null` are written as they appear in the JSON.
- `expectHeader` is a list of checks on the headers of the answer: `ETag` (the header exists) or
  `Content-Type: json` (its value contains the part, in any case).
- Every demand that needs the body reads at most `probe.http.max_body_kb`. When the JSON is longer, the note says so
  and names the setting.

**Test now** shows, for a request, what the last answer looked like: the status, the protocol (`HTTP/1.1` or
`HTTP/2.0`), the content type, the size and the first characters of the body, next to the bar with the time per
stage. The text of the answer stays on the screen of the person who tested; it is stored nowhere, and a saved check
keeps nothing of the answers. The test API returns it as `answer`.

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
| `POST /api/v1/checks/test` | Measure one round without saving: `{"targetId": 2, "kind": "tcp", "settings": {"port": 22}}`. Add `checkId` to keep the saved headers of a check. The answer holds `sent`, `rtts`, `lossPercent`, `note`, `certExpires`, for the kinds with stages (not ping and DNS) `stages` and, for an HTTP check, `answer` (`protocol`, `status`, `contentType`, `size`, `snippet`). |
| `GET /api/v1/targets/{id}/series?check=` | The values of one check; without `check` the first active check answers. |
| `GET /api/v1/series?checks=4,7,9&from=&to=&max_points=` | The values of several checks in one answer: `series` holds `checkId`, `targetId`, `bucketSeconds` and `points` per check, in the order asked for. One request may name `api.max_series_checks` checks (default 100); a check that does not exist is left out. |

`GET /api/v1/targets` lists `label`, `note` (the reason of the latest lost request) and `certExpires` per check.
Errors name the key and the next step, for example "Use a port from 1 to 65535."
