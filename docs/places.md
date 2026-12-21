# Places

Places exist since version 0.15.0, under the name path. Since version @@VERSION@@ the interface says **place** or
**Measured from**; the addresses of the API keep the word `path`.

A place is where a check measures its host from. Every check measures from the place **Server** by default: from the
server, with the source address the operating system chooses. Further places let the same check measure the same host
at the same time over a second uplink of the server, or from a [satellite](satellites.md) at another place. Each place keeps its
own measurements, its own line in the graph and its own alarms, so a problem on one uplink stands out next to the
others.

## Adding an uplink

Open **Satellites** in the sidebar and press **Add uplink** under **This server and its uplinks**. A window
opens. A satellite at another place is added with **Add satellite**, see [satellites](satellites.md).

1. Enter a **Name**, for example `Uplink B`.
2. Enter the **Source address**: an IP address of this machine that belongs to the uplink. Empty means the operating
   system chooses, like the path Server.
3. Press **Test uplink** to measure one ping round from that address to `1.1.1.1` (setting `uplink.test_address`).
4. Press **Add uplink** at the bottom of the panel.

A place with a source address sends its packets from that address. The operating system decides which uplink carries
them, so it has to route that address over the uplink that owns it; see [Routing per uplink](#routing-per-uplink).
The source address of a place replaces the source address of every check that measures over it, also on the place
Server. In a Docker container with bridge networking the address of the host does not belong to the container:
leave the field empty there, and the packets leave over the host.

Since version 0.31.4, saving a source address that no network interface of this machine has, on a place, on a check
or in a setting `probe.<kind>.source_address`, succeeds and shows a warning at that place. Measurements from such an
address fail. The address is saved because an interface can be down for a while; the warning disappears as soon as the
machine has the address.

The place **Server** belongs to Smokeping-ng. It can be renamed and given a source address, and it cannot be deleted.
Deleting another place (menu **⋯** of its row, **Delete**) deletes its measurements; when checks still measure from
it, the interface names how many and asks to type its name first. Over the API the deletion then needs `?confirm=true`.

## Choosing the places of a check

As soon as there is more than the place Server, the form of a check shows **Measured from** with a tick per place and per group.
By default **Use the places of the host** is ticked: the check measures from the places of its host, or of the
folder the host is in (see [folders.md](folders.md#places-of-hosts-and-folders)). Remove that tick and tick every place
the check should measure from. A check with its own places needs at least one.

- Removing the tick of a place stops its measurements and keeps the measured data. Ticking it again continues on the
  same line.
- The settings of the check (count, step, port, headers) apply to every path. A place changes only the source address.
- Cloning a host or copying a check keeps the chosen places.

## Groups

A group bundles places, for example `Uplinks` with Uplink A and Uplink B. A check that ticks the group measures from
every place in it, also from places added to the group later. Groups live at the bottom of the page **Satellites**; a tick
in a group changes it at once for every check that chose it. Deleting a group keeps the single places a check ticked.

## The graph

The row of a check shows one line per place with the name, a state badge and the reason, for example `Uplink B`, **Cannot measure**, `The network is unreachable.`.
On the host page a check over two or more paths draws the median of every place as its own line in one graph. The
table below the graph has a row per place with a tick:

- Remove the tick of a place to take its line out. **When only one place is left, its smoke appears around the line**,
  with the switch **Smoke** above the graph as for a single place. Tick another place again to compare again.
- **Details** at the end of a row (also the name of the place) opens that place alone with the usual smoke graph. The
  address of the page keeps the choice (`?path=`), and **All places** above the graph leads back.

Since version 0.34.0 the choice sits in the table; the menu above the graph is gone.

## Alarms

Alert rules watch every place on its own. An alarm names the place: `Loss on "router via Uplink B" is 100 %`. A check
that measures from only one place keeps the short name of today.

The alarms of one check that start or end close together become one message. It begins with `On every place.` or
`Only on place Uplink B.` and lists the single messages below. The setting `alerts.place_settle_seconds` (default 60,
0 to 600) says how long the first alarm waits for the other places; see [alerts.md](alerts.md#places).

When an alarm starts, the path trace measures the route over the same place, with its source address. The pause of
`trace.min_interval_seconds` counts per host and place.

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
| `alerts.place_settle_seconds` | 60 | How long a started or ended alarm waits for the other places of its check, so that one message names every place. 0 to 600 s. |
| `uplink.test_address` | `1.1.1.1` | The address the test button of an uplink measures when no other is given. A host name or an IP address. |

## API

All addresses need a signed-in session. They keep the word `path` for a place, so programs written against them keep working. A place, a check and a setting with a source address that this machine does not
have carry `"warning": {"message": "...", "hint": "..."}` in every answer that holds them.

| Method and path | What it does |
|---|---|
| `GET /api/v1/paths` | `{"paths": [...], "groups": [...]}`. Every path has `id`, `name`, `kind` (`server` or `agent`, the latter is a satellite), `sourceAddress` and `usage` (the checks that measure over it). |
| `POST /api/v1/paths` | Add an uplink: `{"name": "Uplink B", "sourceAddress": "192.0.2.7"}`. `"kind": "agent"` adds a satellite, see [satellites](satellites.md#api). |
| `PATCH /api/v1/paths/{id}` | Change `name` or `sourceAddress`. |
| `DELETE /api/v1/paths/{id}` | Delete a place. A place in use answers `409` with code `path_in_use`; send `?confirm=true` to delete it with its measurements. The place Server answers `409` with code `path_builtin`. |
| `POST /api/v1/paths/test` | One ping round from `sourceAddress` to `address` (default: the setting `uplink.test_address`). Answers `{"result": {"address", "sent", "rtts", "lossPercent", "note"}}`. |
| `GET /api/v1/path-groups` | The groups with their `members`. |
| `POST /api/v1/path-groups` | Add a group: `{"name": "Uplinks", "members": [2, 3]}`. |
| `PATCH /api/v1/path-groups/{id}` | Change `name` or `members`. |
| `DELETE /api/v1/path-groups/{id}` | Delete a group. |

Checks carry the choice and the rows of their places:

- `POST /api/v1/targets/{id}/checks` and `PATCH /api/v1/checks/{id}` take `"selection": {"paths": [1, 2], "groups": [5]}`.
- `GET /api/v1/targets` lists every check with `selection` and `paths`: `[{"pathId", "name", "checkId", "enabled", "note"}]`,
  the place Server first. `checkId` is the row that holds the measurements of the place; for the place Server it is the
  check itself.
- `GET /api/v1/targets/{id}/series?check=<checkId>` returns the measurements of one place and names it in `path`.
- A row of a place follows its check: changing or deleting it directly answers `409` with code `path_check_readonly`.
