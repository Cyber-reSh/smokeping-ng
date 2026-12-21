# Paths

Paths exist since version 0.15.0.

A path is one way a check measures its host. Every check measures over the path **Server** by default: from the
server, with the source address the operating system chooses. Further paths let the same check measure the same host
at the same time over a second uplink of the server, or from an [agent](agents.md) at another place. Each path keeps its
own measurements, its own line in the graph and its own alarms, so a problem on one uplink stands out next to the
others.

## Adding a path

Open **Agents & paths** in the sidebar and press **Add uplink** under **This server and its uplinks**. A window
opens. An agent at another place is added with **Add agent**, see [agents](agents.md).

1. Enter a **Name**, for example `Uplink B`.
2. Enter the **Source address**: an IP address of this machine that belongs to the uplink. Empty means the operating
   system chooses, like the path Server.
3. Press **Test path** to measure one ping round from that address to `1.1.1.1` (setting `paths.test_address`).
4. Press **Add uplink** at the bottom of the panel.

A path with a source address sends its packets from that address. The operating system decides which uplink carries
them, so it has to route that address over the uplink that owns it; see [Routing per uplink](#routing-per-uplink).
The source address of a path replaces the source address of every check that measures over it, also on the path
Server. In a Docker container with bridge networking the address of the host does not belong to the container:
leave the field empty there, and the packets leave over the host.

Since version 0.31.4, saving a source address that no network interface of this machine has, on a path, on a check
or in a setting `probe.<kind>.source_address`, succeeds and shows a warning at that place. Measurements from such an
address fail. The address is saved because an interface can be down for a while; the warning disappears as soon as the
machine has the address.

The path **Server** belongs to Smokeping-ng. It can be renamed and given a source address, and it cannot be deleted.
Deleting another path (menu **⋯** of its row, **Delete**) deletes its measurements; when checks still measure over
it, the interface names how many and asks to type the name of the path first. Over the API the deletion then needs `?confirm=true`.

## Choosing the paths of a check

As soon as there is more than the path Server, the form of a check shows **Paths** with a tick per path and per path
group. By default **Use the paths of the host** is ticked: the check measures over the paths of its host, or of the
folder the host is in (see [folders.md](folders.md#paths-of-hosts-and-folders)). Remove that tick and tick every path
the check should measure over. A check with its own paths needs at least one.

- Removing the tick of a path stops its measurements and keeps the measured data. Ticking it again continues on the
  same line.
- The settings of the check (count, step, port, headers) apply to every path. A path changes only the source address.
- Cloning a host or copying a check keeps the chosen paths.

## Path groups

A group bundles paths, for example `Uplinks` with Uplink A and Uplink B. A check that ticks the group measures over
every path in it, also over paths added to the group later. Groups live at the bottom of the page **Agents & paths**; a tick
in a group changes it at once for every check that chose it. Deleting a group keeps the single paths a check ticked.

## The graph

The row of a check shows one line per path with the name, a state badge and the reason, for example `Uplink B`, **Cannot measure**, `The network is unreachable.`.
On the host page a check over two or more paths draws the median of every path as its own line in one graph. The
table below the graph has a row per path with a tick:

- Remove the tick of a path to take its line out. **When only one path is left, its smoke appears around the line**,
  with the switch **Smoke** above the graph as for a single path. Tick another path again to compare again.
- **Details** at the end of a row (also the name of the path) opens that path alone with the usual smoke graph. The
  address of the page keeps the choice (`?path=`), and **All paths** above the graph leads back.

Since version @@VERSION@@ the choice sits in the table; the menu **Path** above the graph is gone.

## Alarms

Alert rules watch every path on its own. An alarm names the path: `Loss on "router via Uplink B" is 100 %`. A check
that measures only one path keeps the short name of today.

The alarms of one check that start or end close together become one message. It begins with `On every path.` or
`Only on path Uplink B.` and lists the single messages below. The setting `alerts.path_settle_seconds` (default 60,
0 to 600) says how long the first alarm waits for the other paths; see [alerts.md](alerts.md#paths).

When an alarm starts, the path trace measures the route over the same path, with its source address. The pause of
`trace.min_interval_seconds` counts per host and path.

## Routing per uplink

A source address only helps when the operating system sends packets from it over its own uplink. On Linux this is
policy routing: a routing table per uplink and a rule that picks the table by source address.

```sh
# Uplink B: address 192.0.2.7 on eth1, gateway 192.0.2.1
sudo ip route add default via 192.0.2.1 dev eth1 table 102
sudo ip rule add from 192.0.2.7 table 102
```

Make both lines permanent in the network configuration of the system (for example in netplan with `routing-policy`,
or in `/etc/network/interfaces` with `post-up`). Smokeping-ng in Docker needs the network of the host
(`network_mode: host`), because a container in its own network has none of the addresses of the uplinks; see
[install.md](install.md#several-uplinks).

## Settings

| Setting | Default | What it does |
|---|---|---|
| `alerts.path_settle_seconds` | 60 | How long a started or ended alarm waits for the other paths of its check, so that one message names every path. 0 to 600 s. |
| `paths.test_address` | `1.1.1.1` | The address the test button of a path measures when no other is given. A host name or an IP address. |

## API

All paths need a signed-in session. A path, a check and a setting with a source address that this machine does not
have carry `"warning": {"message": "...", "hint": "..."}` in every answer that holds them.

| Method and path | What it does |
|---|---|
| `GET /api/v1/paths` | `{"paths": [...], "groups": [...]}`. Every path has `id`, `name`, `kind` (`server` or `agent`), `sourceAddress` and `usage` (the checks that measure over it). |
| `POST /api/v1/paths` | Add a path: `{"name": "Uplink B", "sourceAddress": "192.0.2.7"}`. `"kind": "agent"` adds an agent, see [agents](agents.md#api). |
| `PATCH /api/v1/paths/{id}` | Change `name` or `sourceAddress`. |
| `DELETE /api/v1/paths/{id}` | Delete a path. A path in use answers `409` with code `path_in_use`; send `?confirm=true` to delete it with its measurements. The path Server answers `409` with code `path_builtin`. |
| `POST /api/v1/paths/test` | One ping round from `sourceAddress` to `address` (default: the setting `paths.test_address`). Answers `{"result": {"address", "sent", "rtts", "lossPercent", "note"}}`. |
| `GET /api/v1/path-groups` | The groups with their `members`. |
| `POST /api/v1/path-groups` | Add a group: `{"name": "Uplinks", "members": [2, 3]}`. |
| `PATCH /api/v1/path-groups/{id}` | Change `name` or `members`. |
| `DELETE /api/v1/path-groups/{id}` | Delete a group. |

Checks carry the choice and the rows of their paths:

- `POST /api/v1/targets/{id}/checks` and `PATCH /api/v1/checks/{id}` take `"selection": {"paths": [1, 2], "groups": [5]}`.
- `GET /api/v1/targets` lists every check with `selection` and `paths`: `[{"pathId", "name", "checkId", "enabled", "note"}]`,
  the path Server first. `checkId` is the row that holds the measurements of the path; for the path Server it is the
  check itself.
- `GET /api/v1/targets/{id}/series?check=<checkId>` returns the measurements of one path and names it in `path`.
- A row of a path follows its check: changing or deleting it directly answers `409` with code `path_check_readonly`.
