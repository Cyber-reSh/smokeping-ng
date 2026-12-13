# Smokeping-ng

Latency and availability monitoring with the smoke graph you know from SmokePing, rebuilt in Go.
One binary (or one Docker image) brings the measuring engine, storage, web interface, REST API and an MCP server.

Current version: **@@VERSION@@**. Status: early development, stage 1 (core) in progress.

## What it is

- **The smoke graph stays.** A median line with shaded bands from the sorted pings of every round, line color by packet loss. Jitter and loss in one picture.
- **Adding an endpoint takes seconds.** Enter a name or address, Smokeping-ng detects what is there and proposes checks. One click confirms.
- **Modern checks.** Ping, DNS, HTTP(S) with certificate expiry, TCP, API with response assertions, MCP servers.
- **New hosts find you.** DNS zones and name lists are watched, new names land in an inbox.
- **API and MCP first.** Everything the web interface does is available through the REST API and the built-in MCP server.
- **Small and fast.** A static binary, SQLite storage, no Perl, no RRDtool, no extra services.

The roadmap is in five stages: core, checks, discovery and alerts, API tokens and MCP, remote agents and Prometheus export.

## Install

Documentation will appear with the first release. The plan:

```sh
# Docker
docker run -d --name spng -p 8080:8080 -v spng-data:/data ghcr.io/brightcolor/smokeping-ng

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
(the placeholder `@@VERSION@@` above), commits with `[skip ci]` and sets the annotated tag `vX.Y.Z`. Pull requests never
change `VERSION` or create tags by hand.
