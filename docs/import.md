# Importing many hosts

The page **Import hosts** (button "Import many hosts" in the sidebar, or "Import hosts here" on a folder page) creates
folders and hosts from a list in one go. The steps: paste the text or load a file, check the list, choose what to
import, import.

## Formats

The format is detected from the text; the selection on the page can force one.

### List of hosts

One host per line. A line holds a host, a name and a host, or a folder, a name and a host. The columns are separated by
semicolon, comma or tab. The levels of a folder are separated by a slash.

```
192.0.2.10
api.example.de
https://shop.example.de/health
Core router;10.0.0.1
Offices / Berlin;Gateway;10.1.0.1
```

- A host can be a name, an IP address (IPv6 with or without brackets) or a URL; the host is taken from it.
- Lines starting with `#`, empty lines and a header line ending in `address` or `host` are skipped.
- Without a name the host name or address is the name.

### SmokePing configuration

Paste the `*** Targets ***` section, or the whole configuration file.

- A section with `+` is a folder; with a `host` setting it is a host. `++` and deeper make nested folders.
- The `menu` setting is the display name, otherwise the section name.
- Hosts measured by another probe than a ping (`probe = DNS`, `HTTP` and so on) are left out with a remark. The probes
  that count as a ping are the setting `import.smokeping_ping_probes` (default `FPing, FPing6, FPingContinuous`). A
  probe set at a folder applies to everything below it.
- Entries that combine several targets in one `host` setting (multi-host) are left out with a remark.
- The values `step` and `pings` of the section `*** Database ***` are not taken over. The page says so and names the
  values; imported hosts use the settings `check.step_seconds` and `probe.icmp.count` of this server.

## The check

The page lists every host with its folder, name, address and status:

| Status | Meaning | Selected by default |
| --- | --- | --- |
| New | The name is free in its folder and the address is not monitored yet. | yes |
| Address already monitored | A host with the same address exists; the page names it. | no |
| Name already in use | The folder has an item with this name. The entry is left out. | cannot be selected |

Lines that cannot be imported (an unreadable host, too many columns, a name used twice in one folder, an IP address
outside `target.allowed_networks`) are listed with their line number. The other lines stay usable.

## What the import does

Folders that do not exist are created, folders that exist are used. Every host gets a ping check with the settings of
the server. Hosts that fail (for example because someone created the same name in the meantime) are named with the
reason; the others are created anyway. Names are not resolved during the import; a name that does not resolve shows up as a
failing check.

## Settings

| Setting | Default | Meaning |
| --- | --- | --- |
| `import.max_entries` | 1000 | Most hosts one import may hold (1 to 100000). |
| `import.smokeping_ping_probes` | `FPing,FPing6,FPingContinuous` | SmokePing probes whose hosts are imported as ping checks. |
| `target.allowed_networks` | empty | Networks that may be monitored; applies to IP addresses in the list. |
| `target.denied_networks` | loopback, `0.0.0.0/8`, link-local | Networks that are never monitored; IP addresses inside are listed as errors. |
| `check.max_checks`, `check.max_checks_per_address` | 10000, 50 | A host beyond these limits is listed with the reason and left out. |

## API

- `POST /api/v1/imports/preview` with `{"text": "...", "format": "auto", "parentId": 0}` returns `format`, `entries`
  (with `status` and `knownAs`), `issues`, `notes` and `counts`.
- `POST /api/v1/imports` with `{"parentId": 0, "entries": [{"path": ["Offices"], "name": "Gateway", "address": "10.1.0.1"}]}`
  creates the entries and returns `createdHosts`, `createdFolders` and `failed`.

A request may be 1 MB at most; split longer lists.

## Importing the old measurements of SmokePing

The page **Import SmokePing measurements** (link on the page Import hosts) takes over the history of the graphs from
the RRD files of SmokePing, so the graphs of a host reach back to the time before Smokeping-ng. Import the hosts first;
the measurements are stored in the ping check of an existing host.

### Steps

1. Copy the data folder of SmokePing (usually `/var/lib/smokeping`) to the computer you browse with.
2. Open the page and choose the folder (or single `.rrd` files). Files of other kinds are skipped.
3. The page matches every file to a host by its path. Check the matches, choose a host for every file without one or
   leave it out.
4. Start the import. The files are uploaded one after another; every row shows what was added or why a file was
   refused. A refused file does not stop the others. Importing a file again changes nothing.

The match compares the folders and the file name with the folders and the host name, ignoring case, the ending `.rrd`
and the difference between a space, an underscore and a hyphen. SmokePing names its files after the section names of
the configuration, so `Offices/Berlin_Office/Router_1.rrd` finds the host `Router 1` in the folder `Berlin Office`.
Leading parts that name nothing in the tree (such as `smokeping/`) are ignored. When two hosts fit, or a host has
another display name than its section name, the row waits for your choice.

### What is taken over

SmokePing stores per round the answered round-trip times in the data sources `ping1` to `pingN`, the number of lost
packets in `loss` and the median in `median`; RRDtool condenses them into archives of coarser steps. Every archive of
the chosen kind becomes one level of condensed values in Smokeping-ng, with the width of its steps (for the
default SmokePing archives: 5 minutes, 1 hour, 12 hours and 3.5 days). The graph picks the finest level that fits the
chosen time range, the same way as for its own measurements.

- The values are the means over the rounds of a step, which is what the graph of SmokePing shows. The individual
  rounds of the past are not stored by SmokePing and cannot come back.
- Steps without any value (SmokePing did not run) are skipped.
- Only the time before Smokeping-ng measured the host itself is filled. A bucket that reaches into the first own
  measurement is left out.
- Levels that Smokeping-ng condenses itself (setting `retention.rollups`) take over only what is younger than the
  retention of that level, because the housekeeping would delete older values at once. To keep more of the old data,
  raise the days of that level first.
- Existing values are never overwritten.
- Files of other probes than a ping (for example DNS or HTTP) have no `ping1` data sources and are refused with a
  message that names the data sources the file holds.
- Files written on another machine type are read as well, including 32-bit and big-endian machines. A damaged or cut-off
  file is refused with a message.

### Settings

| Setting | Default | Meaning |
| --- | --- | --- |
| `import.rrd_max_file_mb` | 32 | Largest RRD file one upload may hold (1 to 512 MB). |
| `import.rrd_function` | `AVERAGE` | Which archives are taken over: `AVERAGE`, `MAX`, `MIN` or `LAST`. |
| `import.rrd_ping_prefix` | `ping` | Start of the data sources with the round-trip times (`ping1`, `ping2`, ...). |
| `import.rrd_loss_source` | `loss` | Data source with the lost packets per round; empty derives the loss from the missing answers. |
| `import.rrd_median_source` | `median` | Data source with the median; empty takes the median from the answers. |
| `import.max_entries` | 1000 | Also the most files the page matches at once. |

### API

- `POST /api/v1/imports/rrd/match` with `{"paths": ["Offices/Router_1.rrd"]}` returns `matches`, one per path with
  `targetId` (0 when no single host fits) and `hostPath`.
- `POST /api/v1/imports/rrd?target=<host id>&file=<path for messages>` with the RRD file as the body and the header
  `Content-Type: application/octet-stream` returns `pings`, `ownSince` and `levels` (per level `bucketSeconds`, `found`,
  `added`, `from`, `to`).
