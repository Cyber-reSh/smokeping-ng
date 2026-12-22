<p align="center">
  <img src="docs/images/logo.svg" width="72" height="72" alt="">
</p>

<h1 align="center">Smokeping-ng</h1>

<p align="center">
  <strong>Latency and packet loss monitoring with the smoke graph you know from SmokePing,<br>
  rebuilt as one self-hosted program.</strong>
</p>

<p align="center">
  <a href="https://github.com/brightcolor/spng/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/brightcolor/spng?sort=semver&label=release&color=2459d1"></a>
  <a href="https://github.com/brightcolor/spng/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/brightcolor/spng/ci.yml?branch=main&label=CI"></a>
  <a href="LICENSE"><img alt="License: AGPL-3.0" src="https://img.shields.io/badge/license-AGPL--3.0-2459d1"></a>
  <a href="https://github.com/brightcolor/spng/pkgs/container/spng"><img alt="Container image on ghcr.io" src="https://img.shields.io/badge/container-ghcr.io-2459d1?logo=docker&logoColor=white"></a>
  <img alt="Platforms: Linux, FreeBSD, macOS, Windows" src="https://img.shields.io/badge/platforms-Linux%20%C2%B7%20FreeBSD%20%C2%B7%20macOS%20%C2%B7%20Windows-5a616d">
</p>

<p align="center">
  <a href="https://spng.dev">spng.dev</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="https://spng.dev/docs/install/">Install guide</a> ·
  <a href="https://spng.dev/docs/">Documentation</a> ·
  <a href="https://github.com/brightcolor/spng/releases">Releases</a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/screenshot-dark.png">
  <img alt="The host page of Smokeping-ng: a 30-hour smoke graph with the median as a line, the spread of every round as grey smoke, a level shift and one short outage" src="docs/images/screenshot-light.png">
</picture>
<p align="center"><sub>A host page with demo data: 30 hours of pings, one rerouting and one short outage.</sub></p>

An average hides the interesting part. Smokeping-ng sends a round of pings, sorts the answers and draws all of them:
the median as a line, the spread as smoke around it, packet loss as the color of the line. Jitter, evening congestion
and a link that drops one packet in twenty become visible at a glance.

Around that graph Smokeping-ng brings what a monitoring tool needs today: a web interface, storage, alerts and a REST
API in one program. It runs as a container or as a single file that installs itself as a service.

## What you get

- **The smoke graph, interactive.** Zoom by dragging, compare up to eight hosts in one graph, switch to a logarithmic
  scale, export a PNG or share a link to the exact view. A table view gives the same numbers to screen readers.
- **More than ping.** TCP, HTTP(S), DNS and mail sign-in checks (IMAP, JMAP) draw the same graph, so a slow website,
  a slow mail server and a slow line can sit next to each other on one host.
- **Endpoints in seconds.** Paste a host name, an address or a URL. Smokeping-ng resolves it, tests it and proposes
  checks for the ping and every open port.
- **The view from several places.** Measure a host over several uplinks of the server, or from satellites in an office,
  at a customer or on an OPNsense firewall. Each place gets its own line in the same graph.
- **Alerts that explain themselves.** Rules for loss and round-trip time per check. When an alarm starts,
  Smokeping-ng traces the route hop by hop and adds it to the message. Messages go out by ntfy, Telegram, Mattermost,
  email, Gotify, webhooks and the other services of [Shoutrrr](https://nicholas-fedor.github.io/shoutrrr/).
- **Order for many hosts.** Folders hand their checks down to every host inside. The overview lists the problems
  first, and each folder shows its hosts with small graphs, the worst on top.

## Quick start

**Docker**

```sh
docker run -d --name spng --restart unless-stopped -p 8080:8080 -v spng-data:/data \
  --sysctl net.ipv4.ping_group_range="0 2147483647" --cap-add NET_RAW \
  ghcr.io/brightcolor/spng
```

A ready Compose file is [docker-compose.yml](docker-compose.yml).

**Single file as a service** (Linux, FreeBSD, macOS, Windows; amd64 and arm64)

Download the file for your system from the [releases page](https://github.com/brightcolor/spng/releases),
then:

```sh
sudo ./spng install --dry-run   # shows every step and changes nothing
sudo ./spng install             # installs and starts the service
```

**First start**

Open `http://<machine>:8080`. Until an administrator exists, every page leads to the setup. Enter the setup code,
which the server prints in its log and `spng setup-code` shows again, then choose your user name and password.

**Satellites at other places**

Under **Satellites**, press **Add satellite**. The page shows the commands for the remote machine (Linux, macOS,
Windows, Docker, OPNsense), waits for the satellite to connect and lets you tick what it measures. The install command:

```sh
sudo spng satellite install --server https://spng.example.org --token spng_…
```

Satellites also run as a container. On an OPNsense firewall the plugin **os-spng-agent** brings everything along and
gets its own page under **Services**. See [Satellites](docs/satellites.md) and [Satellite on OPNsense](docs/opnsense.md).

## Coming from SmokePing

Paste the Targets section of your SmokePing configuration, and Smokeping-ng creates the folders and hosts in one go.
It can also take over the RRD files, so your graphs keep their history. See [Importing many hosts](docs/import.md).

## Documentation

All pages with navigation and search: [spng.dev/docs](https://spng.dev/docs/).

| Topic | Covers |
| --- | --- |
| [Installing](docs/install.md) | Docker, service install, first start, configuration, sizing |
| [Two-step sign-in](docs/two-step-sign-in.md) | Codes from an authenticator app, recovery codes, reset by the operator |
| [Copies of the database](docs/backup.md) | Daily copies, a copy on demand, going back to a copy |
| [The smoke graph](docs/graph.md) | Reading the graph, zoom, compare, export |
| [Checks](docs/checks.md) and [ping settings](docs/ping-settings.md) | Ping, TCP, HTTP, DNS, IMAP, JMAP, POP3, SMTP, FTP, SSH, SFTP, Redis, PostgreSQL, MySQL, LDAP, NTP, TLS and socket checks, API requests, depths of a sign-in, presets, cloning |
| [Folders](docs/folders.md) and [overview](docs/overview.md) | Host groups, inherited checks, states |
| [Trash](docs/trash.md) | Restoring deleted folders, hosts and checks |
| [Alerts](docs/alerts.md) and [notifications](docs/notifications.md) | Rules, channels, grouped messages |
| [Path trace](docs/traceroute.md) | The route hop by hop, on alarm and on demand |
| [Places](docs/places.md), [satellites](docs/satellites.md) and [OPNsense](docs/opnsense.md) | Several uplinks and remote places |
| [Import](docs/import.md) | Host lists, SmokePing configuration and RRD history |

The REST API lives under `/api/v1` and covers everything the interface does ([description](docs/api.md)).

## Roadmap

Next on the list: watching DNS zones and name lists with an inbox for new hosts, API tokens, a built-in MCP server (read-only by default) and a Prometheus export. The
[issues](https://github.com/brightcolor/spng/issues) show what is in progress.

## Contributing and security

Bug reports, ideas and pull requests are welcome; [CONTRIBUTING.md](CONTRIBUTING.md) explains the workflow.
Please report security problems privately as described in [SECURITY.md](SECURITY.md).
[SUPPORT.md](SUPPORT.md) says where to ask for help, the [code of conduct](CODE_OF_CONDUCT.md) how we work together,
and the [changelog](CHANGELOG.md) what each release changed.

## License

Smokeping-ng is free software under the [GNU Affero General Public License v3.0](LICENSE).
