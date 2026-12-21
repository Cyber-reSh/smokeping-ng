# Satellites

Satellites exist since version 0.17.0, under the name agent. Since version 0.35.0 they are called satellites
everywhere; see [Former names](#former-names) for what keeps working.

A satellite is the same program `spng` on another machine: in an office, at a customer, in a second data centre. It
measures the checks of its [place](places.md) from where it stands and delivers the rounds to the server. The graph of a
host then shows a line from the server and a line from the satellite next to each other, so you see at a glance whether a
problem lies at the host or on the way from one place.

The satellite only talks to the server: every `satellite.poll_seconds` it asks over HTTPS for its checks, and every
`satellite.push_seconds` it delivers its rounds. It needs no open port, no database and no web interface.

## Adding a satellite

The page **Satellites** walks through the steps and shows how far each satellite is. It has had this form since
version 0.33.0.

1. Open **Satellites** in the sidebar, press **Add satellite** and give it a name, for example `Office`.
2. **Install it on the other machine.** The card of the satellite shows the commands. Choose the system of that machine:
   Linux, macOS or Windows (with its processor), Docker or OPNsense. The commands download the program of the same
   version as the server and install it. **The token is shown only now**; the server keeps a fingerprint of it. Close
   the commands with **Done, hide the commands**; **Show setup commands** issues a new token later.
3. **Wait for the first contact.** The page reloads by itself and ticks the step once the satellite asked for its checks.
4. **Choose what it measures.** Press **Choose hosts and folders** and tick them. A tick on a folder covers every host
   in it, also hosts added later. The server keeps measuring as before.

The same choice is possible on a single check, host or folder under **Measured from** (see [places.md](places.md)). A check with
its own choice of places keeps it.

The card shows **Not connected yet** until the satellite asks for its checks for the first time. After that it shows the
last contact, the version of the satellite, the number of checks it measures and its latest problem.

### As a service

The commands of the page download the release file for the system, unpack the program and run the install command.
By hand it is the same: put the program `spng` of the same version on the machine and run

```sh
sudo spng satellite install --server https://spng.example.org --token spng_…
```

The command first asks the server for the checks of the satellite, so a wrong address or token stops it before anything
changes. It sends one test ping, says whether the machine allows pings and then shows its plan:

- a service account `spng`,
- the program file in `/usr/local/bin`,
- the configuration `/etc/spng/satellite.conf` with the server and the token, readable for the service account only,
- the service `spng-satellite` (systemd on Linux, launchd on macOS, the service manager on Windows).

Add `--dry-run` to see the plan without changing anything, `--yes` to skip the question, and `--allow` to limit the
networks the satellite may measure (see below). A second install writes a new configuration, so a new token arrives the
same way.

| Command | What it does |
|---|---|
| `spng satellite install` | Installs and starts the service, as above. |
| `spng satellite status` | Says whether the service is installed and running. |
| `spng satellite check` | Checks the configuration, the server, the token, the clock and pings, one line each with the next step, and changes nothing. `--json` prints the same for other programs. |
| `spng satellite uninstall` | Stops and removes the service. The program file and the configuration stay; delete the configuration, it holds the token. |
| `spng satellite run` | Runs the satellite in the foreground, for a test or a container. |

### On OPNsense

The plugin **os-spng-agent** brings the satellite to an OPNsense firewall, with a page to set it up, its state and a
connection test. See [OPNsense](opnsense.md).

### As a container

```sh
docker run -d --name spng-satellite --restart unless-stopped --no-healthcheck -v spng-satellite:/data \
  --sysctl net.ipv4.ping_group_range="0 2147483647" --cap-add NET_RAW \
  -e SPNG_SATELLITE_SERVER=https://spng.example.org -e SPNG_SATELLITE_TOKEN=spng_… \
  ghcr.io/brightcolor/spng:<version> satellite run
```

`--sysctl` and `--cap-add` allow the pings, `--no-healthcheck` switches off the health check of the image, which asks
the web interface of a server. The volume keeps the rounds that wait for the server when the container is replaced.

### Configuration of the satellite

`spng satellite run` reads the configuration file of `--config`, then the environment, then its flags; a later source
wins.

| File key | Variable | Flag | What it does |
|---|---|---|---|
| `server` | `SPNG_SATELLITE_SERVER` | `--server` | Address of the server, `https://…` (or `http://` on a trusted network). |
| `token` | `SPNG_SATELLITE_TOKEN` | `--token` | The token from the page Satellites. It starts with `spng_`. |
| `allow` | `SPNG_SATELLITE_ALLOW` | `--allow` | Networks the satellite may measure, in CIDR notation and separated by commas, for example `192.0.2.0/24, 2001:db8::/32`. Empty allows what the server allows. |
| `status` | `SPNG_SATELLITE_STATUS` | – | Optional. File the satellite writes its state to after every request and delivery: connected, checks, last contact, last delivery, waiting rounds, latest problem. It never holds the token. Empty writes none. |
| `buffer` | `SPNG_SATELLITE_BUFFER` | – | File for the rounds that wait for the server, so that they survive a restart of the satellite. `spng satellite install` sets it to `buffer.jsonl` in the data folder, the container image to `/data/satellite-buffer.jsonl`, the OPNsense plugin to `/var/db/spng-agent/buffer.jsonl`. Empty keeps the rounds in memory only. |

## What the satellite measures

The satellite measures ping, TCP, HTTP and DNS checks with the settings of the check, at the same slots of the step as the
server would. A check of the satellite leaves from the satellite's own address, so a source address of the check does not
apply there.

- **Allowed networks.** Every check of the satellite stays inside the server settings `target.allowed_networks` and
  `target.denied_networks`, as on the server. When the satellite has an `allow` list, every check stays inside it too: a
  ping checks the address of its host, the other kinds every connection they make (a DNS check the resolver). A check
  outside gets a gap and a note that names the address and the setting.
- **Load per address.** The satellite receives `target.max_packets_per_second`, `target.max_connections_per_second` and
  `target.rate_window_seconds` from the server and keeps its own rounds within them, per address. A round beyond the
  budget leaves a gap with the reason. See [checks.md](checks.md#protection-of-targets).
- **Checks with credentials.** An HTTP check with headers or a body can carry passwords or tokens, and a sign-in check
  (IMAP, JMAP, POP3, SMTP, FTP, SSH, SFTP) carries a password or token, except at the depth ready. The satellite skips such checks and the row of the check says why, until
  **May run checks with credentials** is switched on at the satellite. A mail check on a satellite pauses on its own after a
  refused sign-in, like on the server. Such checks also go out only over TLS (setting `satellite.credentials_need_tls`,
  default `on`): a satellite whose server address is `http://` gets no check with credentials, and the row says why. The
  server believes `X-Forwarded-Proto: https` only from a proxy in `server.trusted_proxies`, so a satellite behind a
  proxy that ends TLS needs that proxy in the list. `spng satellite check` and the start of the satellite tell when the
  address is plain http.
- **Path traces.** When an alarm starts on a row of the satellite, the server asks the satellite to trace the route, so the
  notification shows the way from the satellite's place. A trace stays inside the same networks as the checks: the
  server's `target.allowed_networks` and `target.denied_networks` and the satellite's `allow` list. For an address outside, the satellite answers with a
  note and sends no packet. The satellite also keeps hops, test packets and waiting within the upper limits of the
  `trace.*` settings, whatever the server asks for.
- **Clock.** The server refuses a delivery when the clock of the satellite differs by more than
  `satellite.max_clock_skew_seconds` and shows that at the satellite. Run NTP on the machine of the satellite.

## Address of the server

The satellite sends its token to the configured address only. It follows a redirect within that address (same scheme,
host and port) and refuses every other one with a message that names the target, so set `server` to the final address,
for example the `https://` one.

## When the server is away

The satellite keeps its rounds and delivers them when the server answers again. They arrive marked as late: they
fill the graph and raise no alarms after the fact. Rounds older than `satellite.buffer_hours` are dropped. With the
setting `buffer` the waiting rounds are also written to a file, and a restarted satellite delivers them; the file is
removed once the server has everything. A satellite installed as a service by an earlier version gets the setting when you run
`spng satellite install` again, or when you add the line `buffer = …` to its configuration file.

The server checks the time of every round itself. It drops rounds older than the buffer can hold and rounds of checks
that are switched off, raises no alarm for a round older than `satellite.push_seconds` plus
`satellite.offline_after_seconds` plus the allowed clock difference, and keeps `satellite.max_problem_characters` characters
of the reason a satellite gives.

When the server hears nothing from a satellite for `satellite.offline_after_seconds`, the satellite shows **Offline** and the
notification channels get one message, `The satellite Office is offline`, and another when the satellite is back. A satellite that
never called in raises no message.

## Tokens

- **Issue a new token** in the menu **⋯** of the satellite replaces the token. The old one stops working at once; the satellite needs the new
  one, for example with a second `spng satellite install`.
- **Revoke token** in the same menu stops the satellite. The satellite then shows **No token: no satellite can measure this place.**
- A wrong or revoked token is answered with `401`. The satellite logs that and keeps asking, so a new token in its
  configuration takes effect after a restart of the service.

## Settings

| Setting | Default | What it does |
|---|---|---|
| `satellite.offline_after_seconds` | 180 | Silence after which a satellite counts as offline. 60 to 3600 s. |
| `satellite.poll_seconds` | 15 | How often a satellite asks for its checks and traces. 5 to 300 s. |
| `satellite.push_seconds` | 10 | How often a satellite delivers its rounds. 1 to 300 s. |
| `satellite.buffer_hours` | 24 | How long a satellite keeps rounds the server could not take. 0 to 168 h; 0 keeps none. |
| `satellite.credentials_need_tls` | `on` | `on` hands checks with credentials only to satellites that reach the server over TLS. `off` hands them out over any connection. |
| `satellite.max_clock_skew_seconds` | 30 | Largest difference between the clocks of satellite and server. 5 to 600 s. |
| `satellite.download_url` | release page on GitHub | Where the setup commands download the program from. `{version}`, `{os}`, `{arch}` and `{format}` are filled in. Point it to a mirror for machines without access to GitHub. |
| `satellite.image` | `ghcr.io/brightcolor/spng` | Container image of the Docker command, without a version. |

The satellite takes the intervals from the server with every answer.

## API

The interface uses these endpoints with a signed-in session. The addresses and field names of the API keep the
older words `path` and `agent`, so programs written against them keep working:

| Method and path | What it does |
|---|---|
| `POST /api/v1/paths` | `{"name": "Office", "kind": "agent"}` adds a satellite and answers with `path`, `token` and `setup`: `server`, `install`, `docker` and `downloads` (`os`, `arch`, `command`). |
| `PATCH /api/v1/paths/{id}` | Also takes `allowCredentials`. |
| `POST /api/v1/paths/{id}/token` | Issues a new token; answers like adding. |
| `DELETE /api/v1/paths/{id}/token` | Revokes the token. |

A satellite in `GET /api/v1/paths` also carries `hasToken`, `allowCredentials`, `lastSeen`, `agentVersion`,
`agentProblem` and `offline`.

The satellite itself sends `Authorization: Bearer <token>`:

| Method and path | What it does |
|---|---|
| `GET /api/v1/agent/jobs` | The checks and traces of the satellite, its allowed networks, the intervals and `maxBatchBytes`, the largest delivery the server takes. |
| `POST /api/v1/agent/results` | Delivers rounds: `{"version", "sentAt", "rounds": [{"checkId", "at", "sent", "rtts", "problem", "late"}]}`. The server drops rounds of other places and rounds that cannot be true (more packets than the check sends, more answers than packets, negative times, times in the future) and answers `{"accepted", "dropped"}`. |
| `POST /api/v1/agent/traces` | Delivers the result of a trace. |

Error codes: `agent_unauthorized` (401), `not_an_agent` (409, a token for the place Server), `clock_skew` (422).

## Former names

Until version 0.35.0 a satellite was called agent and a place was called path. The old names keep working:

| Former name | Now | Note |
|---|---|---|
| `spng agent …` | `spng satellite …` | Both run the same commands. Services installed earlier keep running with `spng agent run`. |
| Service `spng-agent`, `/etc/spng/agent.conf` | `spng-satellite`, `/etc/spng/satellite.conf` | A machine that already has the former service keeps it, so a second install replaces it. |
| `SPNG_AGENT_SERVER`, `…_TOKEN`, `…_ALLOW`, `…_STATUS` | `SPNG_SATELLITE_…` | The new name wins when both are set. |
| Settings `agent.*` and `paths.test_address` | `satellite.*` and `uplink.test_address` | Saved values, the configuration file and environment variables move over by themselves. |
| Pages `/agents` and `/paths` | `/satellites` | They lead to the new page. |

The API (`/api/v1/paths`, `/api/v1/agent/…`, the fields `paths`, `pathId` and `kind: "agent"`), the database and the
OPNsense package name `os-spng-agent` keep their names.
