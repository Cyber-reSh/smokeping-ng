# Installing Smokeping-ng

Smokeping-ng sends ICMP echo requests (pings), so the program needs the permission to do that. Each method below
takes care of it.

## Docker

```sh
docker run -d --name spng --restart unless-stopped -p 8080:8080 -v spng-data:/data \
  --sysctl net.ipv4.ping_group_range="0 2147483647" \
  ghcr.io/brightcolor/smokeping-ng
```

The image runs as an unprivileged user. The `sysctl` option lets that user send pings. A ready Compose file is
[docker-compose.yml](../docker-compose.yml). The database lives in the volume at `/data`.

Settings can be given as environment variables: `SPNG_` plus the setting name in capitals with dots replaced by
underscores, for example `SPNG_CHECK_STEP_SECONDS=60`.

## Single file as a service

Download the file for your system from the [releases page](https://github.com/brightcolor/smokeping-ng/releases)
and run it with administrator rights:

```sh
sudo ./spng install --dry-run   # shows every step and changes nothing
sudo ./spng install             # asks once, then installs and starts the service
```

| System | Program | Configuration | Data | Runs as |
| --- | --- | --- | --- | --- |
| Linux, FreeBSD | `/usr/local/bin/spng` | `/etc/spng/spng.conf` | `/var/lib/spng` | user `spng` (systemd unit with only the ping capability) |
| macOS | `/usr/local/bin/spng` | `/usr/local/etc/spng/spng.conf` | `/usr/local/var/spng` | root |
| Windows | `C:\Program Files\Smokeping-ng` | `C:\ProgramData\Smokeping-ng\spng.conf` | `C:\ProgramData\Smokeping-ng\data` | system account |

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

Every round of a check occupies one measuring slot for about `probe.icmp.count` times `probe.icmp.packet_interval_ms`
(4 s with the defaults 20 and 200 ms). The number of slots is `check.max_parallel` (default 100). A rule of thumb:

    checks that fit = check.max_parallel x check.step_seconds / seconds per round

With the defaults that is 100 x 30 / 4 = 750 checks. Measured on a development machine with 1000 checks and answers
after 4 s: with `check.max_parallel = 400` the slots were used to 34 % and every round started on time (about 33 rounds
per second written to the database); with 100 slots all 1000 checks started up to 24 s late.

The web interface and `GET /api/v1/health` warn before it gets that far. The warning appears when

- a round starts later than `health.late_start_seconds` (default 5) after its planned time,
- a round was missed within the last `health.window_minutes` (default 15) and shows as a gap in the graph, or
- the slots are used to `health.utilization_warning_percent` (default 80) or more.

The warning names the next step: raise `check.max_parallel` (it takes effect after a restart), lengthen
`check.step_seconds` or remove checks.

## Reverse proxy

Run Smokeping-ng behind a proxy such as nginx or Caddy for HTTPS. The proxy should send `X-Forwarded-Proto: https`;
the session cookie is then marked `Secure`.
