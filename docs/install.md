# Installing Smokeping-ng

Smokeping-ng sends ICMP echo requests (pings), so the program needs the permission to do that. Each method below
takes care of it. The path trace (see [traceroute.md](traceroute.md)) additionally needs the capability `CAP_NET_RAW`:
the Docker image and the service from `spng install` have it, a single file run by hand gets it with
`sudo setcap cap_net_raw+ep /usr/local/bin/spng`.

## Docker

```sh
docker run -d --name spng --restart unless-stopped -p 8080:8080 -v spng-data:/data \
  --sysctl net.ipv4.ping_group_range="0 2147483647" --cap-add NET_RAW \
  ghcr.io/brightcolor/spng
```

The image runs as an unprivileged user. The `sysctl` option lets that user send pings. `--cap-add NET_RAW` lets it
open the raw sockets of the [path trace](traceroute.md); Docker grants that capability by default, and a container
that drops all capabilities needs this option, otherwise the program does not start. A ready Compose file is
[docker-compose.yml](https://github.com/brightcolor/spng/blob/main/docker-compose.yml). The database lives in the volume at `/data`.

With version 0.26.1 the image moved to `ghcr.io/brightcolor/spng`. An installation that names
`smokeping-ng` in its image line gets no new versions: change the line to the new name. The data stays as it is.

Settings can be given as environment variables: `SPNG_` plus the setting name in capitals with dots replaced by
underscores, for example `SPNG_CHECK_STEP_SECONDS=60`.

## Single file as a service

Download the file for your system from the [releases page](https://github.com/brightcolor/spng/releases)
and run it with administrator rights:

```sh
sudo ./spng install --dry-run   # shows every step and changes nothing
sudo ./spng install             # asks once, then installs and starts the service
```

| System | Program | Configuration | Data | Runs as |
| --- | --- | --- | --- | --- |
| Linux | `/usr/local/bin/spng` | `/etc/spng/spng.conf` | `/var/lib/spng` | user `spng` (systemd unit with only the ping capability) |
| FreeBSD | `/usr/local/bin/spng` | `/etc/spng/spng.conf` | `/var/lib/spng` | root (rc.d service; FreeBSD lets only root send pings) |
| macOS | `/usr/local/bin/spng` | `/usr/local/etc/spng/spng.conf` | `/usr/local/var/spng` | root |
| Windows | `C:\Program Files\Smokeping-ng` | `C:\ProgramData\Smokeping-ng\spng.conf` | `C:\ProgramData\Smokeping-ng\data` | system account |

On Windows the installation lets only the system account and the administrators read the configuration and data
folders, because they hold the database, the key file and the token of a satellite. An installation made before version
0.29.0 gets these permissions when you run `spng install` (or `spng satellite install`) again. A folder of your own
choice that existed before the installation keeps its permissions; restrict it yourself.

Every path, the listen address, the service name and the user can be changed with flags (`spng install --help`).
Running `spng install` again updates the program file and keeps configuration and data.

`spng status` shows whether the service runs. `spng uninstall` removes the service and leaves program, configuration
and data in place.

## First start

1. Open `http://<machine>:8080/setup`. Until an administrator exists, every page leads there.
2. Enter the setup code. The server prints it in its log when it starts, and `spng setup-code` shows it again
   (as the service user on Linux: `sudo -u spng spng setup-code --config /etc/spng/spng.conf`).
3. Choose a user name and password. Afterwards the setup page is closed.

## Configuration

Settings come from four places; later ones win: built-in default, configuration file (`key = value` lines), environment
variable, and values saved in the web interface under **Settings**. Each setting has bounds, a check with a readable
message and a short help text in the interface.

## How many checks fit

All checks send their pings through one shared ICMP socket per address family, and finished rounds are written to
the database in batches. A round in progress costs a few kilobytes of memory and no socket of its own. Every round
occupies one measuring slot for about `probe.icmp.count` times `probe.icmp.packet_interval_ms` (4 s with the defaults
20 and 200 ms). The number of slots is `check.max_parallel` (default 2000). A rule of thumb:

    checks that fit = check.max_parallel x check.step_seconds / seconds per round

With the defaults that is 2000 x 30 / 4 = 15,000 checks. For more checks raise `check.max_parallel` (it takes effect
after a restart) or lengthen `check.step_seconds`.

Measured on a 2-core ARM server (Oracle Ampere) with real pings to the machine itself, five pings per round:

| Concurrent checks | Rounds per second | Answers | CPU (of one core) |
|---|---|---|---|
| 500 | 1,184 | 100 % | 13 % (before the shared socket: 21 %) |
| 2,000 | 4,706 | 99.99 % | 38 % (before: 64 %) |
| 5,000 | 9,858 | 98.4 % | 80 % (before: one core fully used at 6,445 rounds per second) |

These rounds follow each other without a pause, which is far more than real checks do (one round per step). The
database takes more than 100,000 rounds per second in batches (a single transaction per round managed about 13,000).

The whole path (scheduler, batched writer and database, with answers simulated after 4 s) ran 12,000 checks at a
30 s step with the default settings: no round started late or was missed, and the slots were used to 80 %.

Two settings help when thousands of checks answer at the same moment: `probe.icmp.receive_buffer_kb` (default 4096)
is the receive buffer of the ping socket, and Linux caps it at `net.core.rmem_max`. `probe.icmp.dns_cache_seconds`
(default 300) remembers resolved host names so that the name server is not asked every round. What happens while the
name server is silent stands in [Ping settings](ping-settings.md#when-the-name-server-gives-no-answer).

The web interface and `GET /api/v1/health` warn before it gets that far. The warning appears when

- a round starts later than `health.late_start_seconds` (default 5) after its planned time,
- a round was missed within the last `health.window_minutes` (default 15) and shows as a gap in the graph, or
- the slots are used to `health.utilization_warning_percent` (default 80) or more.

A warning also appears when finished rounds cannot be saved, for example because the disk is full. The rounds wait in
memory, up to `store.write_queue_rounds`, and are saved as soon as the database takes them.

A warning that lasts `health.notify_after_minutes` (default 5) also goes to the notification channels, see
[notifications.md](notifications.md#problems-of-the-server-itself). A failed copy of the database counts as well, see
[backup.md](backup.md).

For a monitor, `GET /healthz` answers without a sign-in: `{"status":"ok"}`, or `{"status":"degraded"}` while one of these
warnings is active. The status code stays 200 in both cases, so that a proxy keeps showing the interface that explains the
problem; it is 503 when the database does not answer at all.

The warning names the next step: raise `check.max_parallel` (it takes effect after a restart), lengthen
`check.step_seconds` or remove checks.

Condensing and removing old values runs every `retention.consolidate_interval_minutes`. One run over 10,000 checks
took about 5 s (desktop PC, one hour of rounds per check). It works check by check, so new rounds are saved in between.
One goroutine reads the answers of a ping socket; it takes in about 20 million answers per second.

The pages and the API read through `store.connections` connections to the database (default 8), which stay open
between requests. A request beyond that number waits for a free connection. With many people on the interface at the
same time, raise it; each connection needs a few megabytes of memory. In a test with 40 requests at once on Windows,
keeping the connections open brought the slowest twentieth of the answers from 206–355 ms down to 46–49 ms.

## Disk space

One check with the default settings (a round of 20 pings every 30 s) needs about 6 to 7 MB once all retention
levels are full, so about 6 to 7 GB for 1000 checks:

| Level | Kept | Per check |
|---|---|---|
| Raw rounds | `retention.raw_days`, 14 days | 2.3 to 3 MB |
| 5 minute values | `retention.rollups`, 90 days | about 2 MB |
| Hourly values | 730 days | about 1.4 MB |
| Daily values | 3650 days | about 0.3 MB |

A stored round takes 56 to 74 bytes and a condensed value 70 to 90 bytes, depending on how far the round trip times
lie apart. `retention.raw_days` and `retention.rollups` set how much is kept. The file keeps its size when you lower
them; the freed space is used again.

Since version 0.31.0 a round takes about half the space (before: about 118 bytes). Older rows stay readable and are
replaced as they age. An older version cannot read the new rows, so take a copy of the database before going back.

## Several uplinks

A server with two or more uplinks can measure each host over every uplink at once with [places](places.md). Each place
sends from an address of its uplink, so the server needs those addresses and a routing rule per address:

```sh
# Uplink B: address 192.0.2.7 on eth1, gateway 192.0.2.1
sudo ip route add default via 192.0.2.1 dev eth1 table 102
sudo ip rule add from 192.0.2.7 table 102
```

The single file as a service sees the addresses of the machine directly. In Docker the container needs the network of
the host, because its own network has none of these addresses. Replace `ports:` in the Compose file with:

```yaml
    network_mode: host
```

The interface then listens on port 8080 of the host (setting `server.listen`).

## Satellites at other places

A satellite is the same program on another machine and measures from there for this server. Add it on the page
**Satellites**, which shows the commands for the system of that machine; they end with the install command:

```sh
sudo spng satellite install --server https://spng.example.org --token spng_…
```

The satellite only connects out to the server over HTTPS, so behind a reverse proxy the paths under `/api/v1/agent/` must
reach the server like the rest of `/api`. See [satellites](satellites.md).

## Reverse proxy

Run Smokeping-ng behind a proxy such as nginx or Caddy for HTTPS. The proxy should send `X-Forwarded-Proto: https`;
the session cookie is then marked `Secure`.

Smokeping-ng takes the address of a visitor from `X-Forwarded-For` only when the request comes from a proxy in
`server.trusted_proxies`. The default trusts a proxy on the same machine (`127.0.0.0/8`, `::1/128`). Requests from
any other sender count with the address of their connection.

**A proxy in a container or on another machine has to be entered**, otherwise all its visitors count as one address
at the sign-in limits. Give its address or its network, for example in Docker Compose:

```yaml
environment:
  SPNG_SERVER_TRUSTED_PROXIES: "172.18.0.0/16"
```

The log names the sender of an ignored `X-Forwarded-For` header once after every start. Versions before 0.29.0
trusted all private networks by default.

`server.read_timeout_seconds`, `server.write_timeout_seconds` and `server.idle_timeout_seconds` limit how long a slow
or idle client keeps a connection.

Every answer carries headers that protect the interface in the browser: `Content-Security-Policy` (setting
`server.content_security_policy`; scripts, styles and data only from the server itself), `X-Frame-Options`
(`server.frame_options`, default `DENY`), `Referrer-Policy` (`server.referrer_policy`, default `same-origin`) and
`X-Content-Type-Options: nosniff`. A proxy that sets the same headers can stay as it is; empty a setting to leave its
header to the proxy alone. `Strict-Transport-Security` belongs to the proxy, because only it knows whether the site
is reached over HTTPS.

The server compresses answers from `server.compress_min_bytes` (default 1400) on with gzip; the scripts and styles of
the interface go out with brotli to browsers that take it (since version @@VERSION@@, made once by the build). Set the size to 0 when
a proxy in front compresses already. Browsers keep the scripts, styles and fonts of the interface for `server.asset_cache_days`
(default 365) without asking again; their names change with every version, so an update shows at once.

## Scripts that use the API

Every `POST`, `PUT` and `PATCH` under `/api/` needs the header `Content-Type: application/json`, also without a body.
This keeps forms on other sites, neighbouring subdomains included, from changing anything.

## Sign-in protection

- **Two-step sign-in.** An account can require a code from an authenticator app (TOTP) after the password. See
  [Two-step sign-in](two-step-sign-in.md).
- **Per account.** After `auth.max_failed_logins` wrong passwords or codes in a row, the account is locked for
  `auth.lockout_minutes`. Attempts that run at the same time are counted one by one.
- **Per address.** After `auth.max_failures_per_address` failed sign-ins, codes or setup codes within
  `auth.address_window_minutes`, sign-ins from that address pause until the window has passed. IPv6 addresses count
  together per network of `auth.address_ipv6_prefix` bits (default `/64`). Sign-ins from other addresses go on.
- **Memory.** Checking a password needs about 19 MB of memory. At most `auth.max_concurrent_logins` checks run at
  once; further sign-ins wait for a free place.

## Settings that are read at start

`server.listen`, `data.dir` and `security.key_file` come from the configuration file or the environment only
(for example `SPNG_SERVER_LISTEN`). The settings page shows them and does not save them.

## Saving measurements

While the database is busy, saving finished rounds is tried again (`store.write_retries`, default 5, with
`store.write_retry_wait_ms`, default 2000). Rounds that arrive late, for example from a satellite that was cut off,
are counted in the condensed values for `retention.late_rounds_minutes` (default 60).

## Checking where a download comes from

Every release file and container image carries a signed statement of the workflow that built it, and a list of its
components (SBOM). With the GitHub CLI:

```sh
gh attestation verify spng_<version>_linux_amd64.tar.gz --repo brightcolor/spng
gh attestation verify oci://ghcr.io/brightcolor/spng:<version> --repo brightcolor/spng
```
