# Smokeping-ng

Latency and availability monitoring with the smoke graph you know from SmokePing, rebuilt in Go.
One binary (or one Docker image) brings the measuring engine, storage, web interface and REST API.

Current version: **0.1.0**. Status: stage 1 (core) is complete; the later stages are the roadmap below.

## What works today

- **The smoke graph.** A median line with shaded bands from the sorted pings of every round, line color by packet loss, gaps and outages visible. Zoom by dragging, custom ranges, logarithmic scale, SmokePing-style legend, PNG export and links that open the same view, hover for exact values, a table view for screen readers. Compare up to 8 hosts in one graph. See [docs/graph.md](docs/graph.md).
- **Adding an endpoint takes seconds.** Paste a host name, an IP address or a URL. Smokeping-ng extracts the host, resolves it, tests it and proposes checks for the ping and for every open port (TCP, HTTP, HTTPS). One click confirms.
- **Ping settings per host.** Pings per round, packet size, IP version, source address and step can be set for a single host. See [docs/ping-settings.md](docs/ping-settings.md).
- **Bulk import.** Paste a list of hosts, load a file or paste the Targets section of a SmokePing configuration; folders and hosts are created in one go. The old measurements of SmokePing (RRD files) can be taken over, so the graphs keep their history. See [docs/import.md](docs/import.md).
- **Path trace.** When an alarm starts, Smokeping-ng measures the route to the host hop by hop and adds the path to the notification; a button on the host page does the same on demand. See [docs/traceroute.md](docs/traceroute.md).
- **Ping, TCP, HTTP and DNS checks** next to each other on one host. Every check gives round-trip times and loss per round and draws the same smoke graph; websites, APIs and MCP servers have presets, and a test button measures one round before you save. Ping rounds hold 20 pings by default. All rounds are rolled up for long ranges (3 hours up to 360 days). See [docs/checks.md](docs/checks.md).
- **Paths.** One check can measure its host over several uplinks of the server at once, each from its own source address, with a line per path in one graph, alarms that name the path and one message per check. Path groups bundle uplinks. See [docs/paths.md](docs/paths.md).
- **Agents.** The same program on another machine measures the checks of its path from there and delivers the rounds over HTTPS, so one graph shows the view from the server and from other places. It installs itself with `spng agent install`, runs as a container or as the OPNsense plugin os-spng-agent with its own page ([docs/opnsense.md](docs/opnsense.md)). See [docs/agents.md](docs/agents.md).
- **States and overviews.** Every host shows whether it answers, is degraded or down, worked out from loss and round-trip time with limits you set. The start page lists the problems first; a folder page shows its hosts with small smoke graphs, the worst on top. See [docs/overview.md](docs/overview.md).
- **Folders as host groups.** Create folders and subfolders in the interface and order folders and hosts by dragging them in the sidebar. Checks and paths set on a folder reach every host inside, also in subfolders; a host keeps its own checks and can switch an inherited one off. See [docs/folders.md](docs/folders.md).
- **Cloning.** A host can be cloned with its checks and alert rules, and a check can be copied to another host. See [docs/checks.md](docs/checks.md#cloning).
- **A web interface** with folders, dark mode, setup and sign-in, and a settings page for every behavior of the server.
- **A REST API** under `/api/v1` for everything the interface does.
- **Small and fast.** A static binary, SQLite storage, no Perl, no RRDtool, no extra services.
- **Easy to run.** A Docker image, or one file that installs itself as a service with `spng install`.

## Roadmap

1. Core (done): ICMP, smoke graph, interface, API, service install.
2. More checks: DNS, HTTP(S) with certificate expiry, TCP, API with response assertions, MCP servers.
3. Discovery and alerts: alert rules for every kind of check (see [docs/alerts.md](docs/alerts.md)) and notifications by
   ntfy, Telegram, Mattermost, email, webhook and more (see [docs/notifications.md](docs/notifications.md)) are done;
   watching DNS zones and name lists with an inbox for new hosts comes next.
4. API tokens, OpenAPI description and the built-in MCP server (read-only by default).
5. Remote agents (done, see [docs/agents.md](docs/agents.md)), Prometheus export.

## Install

The full guide is in [docs/install.md](docs/install.md). The short version:

```sh
# Docker
docker run -d --name spng -p 8080:8080 -v spng-data:/data \
  --sysctl net.ipv4.ping_group_range="0 2147483647" --cap-add NET_RAW ghcr.io/brightcolor/smokeping-ng

# Single file, installs itself as a service
sudo ./spng install
```

On first start Smokeping-ng asks you to create the first administrator. The setup code is printed in the log
and by `spng setup-code`.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Smokeping-ng is licensed under the [GNU AGPL-3.0](LICENSE).

## Version and tag

Pull requests carry exactly one label: `major` for breaking changes, `minor` for new features, `patch` for fixes
(`patch` is the default). On merge, CI computes the next version, writes it into `VERSION` and into this README
(the placeholder `0.1.0` above), commits with `[skip ci]` and sets the annotated tag `vX.Y.Z`. Pull requests never
change `VERSION` or create tags by hand.
