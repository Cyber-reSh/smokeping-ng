# Agents

Agents exist since version 0.17.0.

An agent is the same program `spng` on another machine: in an office, at a customer, in a second data centre. It
measures the checks of its [path](paths.md) from where it stands and delivers the rounds to the server. The graph of a
host then shows a line from the server and a line from the agent next to each other, so you see at a glance whether a
problem lies at the host or on the way from one place.

The agent only talks to the server: every `agent.poll_seconds` it asks over HTTPS for its checks, and every
`agent.push_seconds` it delivers its rounds. It needs no open port, no database and no web interface.

## Adding an agent

The page **Agents & paths** walks through three steps and shows how far each agent is. It has had this form since
version @@VERSION@@.

1. Open **Agents & paths** in the sidebar, press **Add agent** and give it a name, for example `Office`.
2. **Install it on the other machine.** The card of the agent shows the commands. Choose the system of that machine:
   Linux, macOS or Windows (with its processor), Docker or OPNsense. The commands download the program of the same
   version as the server and install it. **The token is shown only now**; the server keeps a fingerprint of it. Close
   the commands with **Done, hide the commands**; **Show setup commands** issues a new token later.
3. **Wait for the first contact.** The page reloads by itself and ticks the step once the agent asked for its checks.
4. **Choose what it measures.** Press **Choose hosts and folders** and tick them. A tick on a folder covers every host
   in it, also hosts added later. The server keeps measuring as before.

The same choice is possible on a single check, host or folder under **Paths** (see [paths.md](paths.md)). A check with
its own choice of paths keeps it.

The card shows **Not connected yet** until the agent asks for its checks for the first time. After that it shows the
last contact, the version of the agent, the number of checks it measures and its latest problem.

### As a service

The commands of the page download the release file for the system, unpack the program and run the install command.
By hand it is the same: put the program `spng` of the same version on the machine and run

```sh
sudo spng agent install --server https://spng.example.org --token spng_…
```

The command first asks the server for the checks of the agent, so a wrong address or token stops it before anything
changes. It sends one test ping, says whether the machine allows pings and then shows its plan:

- a service account `spng`,
- the program file in `/usr/local/bin`,
- the configuration `/etc/spng/agent.conf` with the server and the token, readable for the service account only,
- the service `spng-agent` (systemd on Linux, launchd on macOS, the service manager on Windows).

Add `--dry-run` to see the plan without changing anything, `--yes` to skip the question, and `--allow` to limit the
networks the agent may measure (see below). A second install writes a new configuration, so a new token arrives the
same way.

| Command | What it does |
|---|---|
| `spng agent install` | Installs and starts the service, as above. |
| `spng agent status` | Says whether the service is installed and running. |
| `spng agent check` | Checks the configuration, the server, the token, the clock and pings, one line each with the next step, and changes nothing. `--json` prints the same for other programs. |
| `spng agent uninstall` | Stops and removes the service. The program file and the configuration stay; delete the configuration, it holds the token. |
| `spng agent run` | Runs the agent in the foreground, for a test or a container. |

### On OPNsense

The plugin **os-spng-agent** brings the agent to an OPNsense firewall, with a page to set it up, its state and a
connection test. See [OPNsense](opnsense.md).

### As a container

```sh
docker run -d --name spng-agent --restart unless-stopped --no-healthcheck \
  --sysctl net.ipv4.ping_group_range="0 2147483647" --cap-add NET_RAW \
  -e SPNG_AGENT_SERVER=https://spng.example.org -e SPNG_AGENT_TOKEN=spng_… \
  ghcr.io/brightcolor/spng:<version> agent run
```

`--sysctl` and `--cap-add` allow the pings, `--no-healthcheck` switches off the health check of the image, which asks
the web interface of a server.

### Configuration of the agent

`spng agent run` reads the configuration file of `--config`, then the environment, then its flags; a later source
wins.

| File key | Variable | Flag | What it does |
|---|---|---|---|
| `server` | `SPNG_AGENT_SERVER` | `--server` | Address of the server, `https://…` (or `http://` on a trusted network). |
| `token` | `SPNG_AGENT_TOKEN` | `--token` | The token from the page Agents & paths. It starts with `spng_`. |
| `allow` | `SPNG_AGENT_ALLOW` | `--allow` | Networks the agent may measure, in CIDR notation and separated by commas, for example `192.0.2.0/24, 2001:db8::/32`. Empty allows what the server allows. |
| `status` | `SPNG_AGENT_STATUS` | – | Optional. File the agent writes its state to after every request and delivery: connected, checks, last contact, last delivery, waiting rounds, latest problem. It never holds the token. Empty writes none. |

## What the agent measures

The agent measures ping, TCP, HTTP and DNS checks with the settings of the check, at the same slots of the step as the
server would. A check of the agent leaves from the agent's own address, so a source address of the check does not
apply there.

- **Allowed networks.** Every check of the agent stays inside the server settings `target.allowed_networks` and
  `target.denied_networks`, as on the server. When the agent has an `allow` list, every check stays inside it too: a
  ping checks the address of its host, the other kinds every connection they make (a DNS check the resolver). A check
  outside gets a gap and a note that names the address and the setting.
- **Load per address.** The agent receives `target.max_packets_per_second`, `target.max_connections_per_second` and
  `target.rate_window_seconds` from the server and keeps its own rounds within them, per address. A round beyond the
  budget leaves a gap with the reason. See [checks.md](checks.md#protection-of-targets).
- **Checks with credentials.** An HTTP check with headers or a body can carry passwords or tokens, and an IMAP or JMAP
  check always carries a password or token. The agent skips such checks and the row of the check says why, until
  **May run checks with credentials** is switched on at the path. A mail check on an agent pauses on its own after a
  refused sign-in, like on the server.
- **Path traces.** When an alarm starts on a row of the agent, the server asks the agent to trace the route, so the
  notification shows the way from the agent's place. A trace stays inside the same networks as the checks: the
  server's `target.allowed_networks` and `target.denied_networks` and the agent's `allow` list. For an address outside, the agent answers with a
  note and sends no packet. The agent also keeps hops, test packets and waiting within the upper limits of the
  `trace.*` settings, whatever the server asks for.
- **Clock.** The server refuses a delivery when the clock of the agent differs by more than
  `agent.max_clock_skew_seconds` and shows that at the path. Run NTP on the machine of the agent.

## Address of the server

The agent sends its token to the configured address only. It follows a redirect within that address (same scheme,
host and port) and refuses every other one with a message that names the target, so set `server` to the final address,
for example the `https://` one.

## When the server is away

The agent keeps its rounds in memory and delivers them when the server answers again. They arrive marked as late: they
fill the graph and raise no alarms after the fact. Rounds older than `agent.buffer_hours` are dropped; a restart of
the agent drops what it holds.

The server checks the time of every round itself. It drops rounds older than the buffer can hold and rounds of checks
that are switched off, raises no alarm for a round older than `agent.push_seconds` plus
`agent.offline_after_seconds` plus the allowed clock difference, and keeps `agent.max_problem_characters` characters
of the reason an agent gives.

When the server hears nothing from an agent for `agent.offline_after_seconds`, the path shows **Offline** and the
notification channels get one message, `Path Office is offline`, and another when the agent is back. An agent that
never called in raises no message.

## Tokens

- **Issue a new token** in the menu **⋯** of the path replaces the token. The old one stops working at once; the agent needs the new
  one, for example with a second `spng agent install`.
- **Revoke token** in the same menu stops the agent. The path then shows **No token: no agent can measure this path.**
- A wrong or revoked token is answered with `401`. The agent logs that and keeps asking, so a new token in its
  configuration takes effect after a restart of the service.

## Settings

| Setting | Default | What it does |
|---|---|---|
| `agent.offline_after_seconds` | 180 | Silence after which an agent counts as offline. 60 to 3600 s. |
| `agent.poll_seconds` | 15 | How often an agent asks for its checks and traces. 5 to 300 s. |
| `agent.push_seconds` | 10 | How often an agent delivers its rounds. 1 to 300 s. |
| `agent.buffer_hours` | 24 | How long an agent keeps rounds the server could not take. 0 to 168 h; 0 keeps none. |
| `agent.max_clock_skew_seconds` | 30 | Largest difference between the clocks of agent and server. 5 to 600 s. |
| `agent.download_url` | release page on GitHub | Where the setup commands download the program from. `{version}`, `{os}`, `{arch}` and `{format}` are filled in. Point it to a mirror for machines without access to GitHub. |
| `agent.image` | `ghcr.io/brightcolor/spng` | Container image of the Docker command, without a version. |

The agent takes the intervals from the server with every answer.

## API

The interface uses these endpoints with a signed-in session:

| Method and path | What it does |
|---|---|
| `POST /api/v1/paths` | `{"name": "Office", "kind": "agent"}` adds an agent and answers with `path`, `token` and `setup`: `server`, `install`, `docker` and `downloads` (`os`, `arch`, `command`). |
| `PATCH /api/v1/paths/{id}` | Also takes `allowCredentials`. |
| `POST /api/v1/paths/{id}/token` | Issues a new token; answers like adding. |
| `DELETE /api/v1/paths/{id}/token` | Revokes the token. |

An agent path in `GET /api/v1/paths` also carries `hasToken`, `allowCredentials`, `lastSeen`, `agentVersion`,
`agentProblem` and `offline`.

The agent itself sends `Authorization: Bearer <token>`:

| Method and path | What it does |
|---|---|
| `GET /api/v1/agent/jobs` | The checks and traces of the agent, its allowed networks, the intervals and `maxBatchBytes`, the largest delivery the server takes. |
| `POST /api/v1/agent/results` | Delivers rounds: `{"version", "sentAt", "rounds": [{"checkId", "at", "sent", "rtts", "problem", "late"}]}`. The server drops rounds of other paths and rounds that cannot be true (more packets than the check sends, more answers than packets, negative times, times in the future) and answers `{"accepted", "dropped"}`. |
| `POST /api/v1/agent/traces` | Delivers the result of a trace. |

Error codes: `agent_unauthorized` (401), `not_an_agent` (409, a token for a server path), `clock_skew` (422).
