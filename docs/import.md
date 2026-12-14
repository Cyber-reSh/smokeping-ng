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

## API

- `POST /api/v1/imports/preview` with `{"text": "...", "format": "auto", "parentId": 0}` returns `format`, `entries`
  (with `status` and `knownAs`), `issues`, `notes` and `counts`.
- `POST /api/v1/imports` with `{"parentId": 0, "entries": [{"path": ["Offices"], "name": "Gateway", "address": "10.1.0.1"}]}`
  creates the entries and returns `createdHosts`, `createdFolders` and `failed`.

A request may be 1 MB at most; split longer lists.
