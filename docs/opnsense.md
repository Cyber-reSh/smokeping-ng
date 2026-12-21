# Satellite on OPNsense

The plugin **os-spng-agent** (the package keeps its name from the time the satellite was called agent) runs a Smokeping-ng [satellite](satellites.md) on an OPNsense firewall. You set it up on the page
**Services > Smokeping-ng Satellite**: server, token and allowed networks. The page shows whether the satellite runs and
reaches the server, tests the connection and shows the log. The plugin brings the program file `spng` with it, so the
firewall needs nothing else.

A firewall is a good place for a satellite: it sits directly at the line, so the graph shows whether latency and loss
start inside your own network or on the way out.

Available since version 0.21.0, for OPNsense 26.7 on amd64.

Since version 0.27.0 the package source is `https://spng.dev/opnsense`. The address of version 0.26.1,
`brightcolor.github.io/spng`, redirects there. A firewall set up with an earlier version asks
`brightcolor.github.io/smokeping-ng` and gets no updates: run the line of step 1 once more, then update as usual.

## 1. Add the package source

The plugin comes from the package source of Smokeping-ng on GitHub Pages. Add it once, as root on the firewall
(Console or SSH, option 8 "Shell"):

```sh
fetch -o - https://spng.dev/opnsense/setup.sh | sh
```

The script writes the public key of the source to `/usr/local/etc/pkg/keys/spng.pub` and the source itself to
`/usr/local/etc/pkg/repos/spng.conf`, then reads the source once. If the signature does not fit the key, it removes
both files again and says so.

By hand, the same in two files:

```sh
fetch -o /usr/local/etc/pkg/keys/spng.pub https://spng.dev/opnsense/spng.pub
fetch -o /usr/local/etc/pkg/repos/spng.conf https://spng.dev/opnsense/spng.conf
pkg update -r spng
```

The public key is also in this repository as [`packaging/opnsense/spng.pub`](https://github.com/brightcolor/spng/blob/main/packaging/opnsense/spng.pub). Compare
it with the one on the firewall if you want to be sure: `sha256 /usr/local/etc/pkg/keys/spng.pub` on the firewall
and `sha256sum packaging/opnsense/spng.pub` here give the same value.

## 2. Install the plugin

Open **System > Firmware > Plugins**, search for `os-spng-agent` and install it. Updates arrive with the normal
firmware updates of the firewall.

## 3. Add the satellite on the server

On the page **Satellites** of your Smokeping-ng server press **Add satellite** and give it a name such as
`Firewall office`. Choose **OPNsense** on its card: it shows the server address and the token of the satellite. **The
token is shown only once**; copy it.

## 4. Set up the satellite

On the firewall open **Services > Smokeping-ng Satellite**:

| Field | What to enter |
|---|---|
| Enabled | Tick it, so the satellite runs and starts with the firewall. |
| Server | Address of the web interface of the server, for example `https://spng.example.org`. Use https, so that the token travels encrypted. |
| Token | The token from step 3. It starts with `spng_`. Leave the field empty later to keep the saved token. |
| Allowed networks | Optional. Networks this satellite may measure, in CIDR notation, one entry each, for example `10.0.0.0/8`. Empty allows what the server allows. |

Press **Test connection** before you save: it tests the values in the form without saving them. Then press **Apply**.
The state at the top of the page shows within a few seconds whether the satellite runs and reports to the server; on the
server the card of the satellite shows its last contact.

Finally press **Choose hosts and folders** on that card and tick what the firewall measures.

## What the connection test checks

| Check | Fails when | Next step |
|---|---|---|
| config | Server or token is missing or not in the right form. | Correct the marked field. |
| server | The firewall gets no answer from the address, or an answer that is not Smokeping-ng. | Check the address, DNS and the rules of the firewall for outgoing HTTPS. |
| token | The server refuses the token. | Copy the token again, or issue a new token on the server. |
| clock | The clock of the firewall is further off the server than `satellite.max_clock_skew_seconds` allows. | Switch on the time service under **Services > Network Time**. |
| ping | The satellite may not send pings. | Reinstall the plugin; the satellite runs as root, because FreeBSD lets only root send pings. |

A check after a failed one shows **skipped**: without a usable answer of the server it cannot be checked.

## Where the token is stored

OPNsense keeps the settings of every plugin in its configuration `/conf/config.xml`, also the token. That is how all
plugins with credentials work, and it means the token is part of every configuration backup of the firewall. Treat
those backups as secret. The page never shows the token again; the configuration of the satellite
(`/usr/local/etc/spng/agent.conf`) is readable for root only.

To replace a token, choose **Issue a new token** in the menu **⋯** of the satellite on the server, paste the new token and
press **Apply**.

## Log and files

| What | Where |
|---|---|
| Log | **Services > Smokeping-ng Satellite > Log File**, or the box at the bottom of the page. OPNsense writes one file a day to `/var/log/spngagent/`. |
| Configuration | `/usr/local/etc/spng/agent.conf`, written from the settings of the page. Changes in the file are overwritten. |
| State for the page | `/var/run/spng-agent/status.json` (holds no token). |
| Service | `service spng_agent status`, also listed under **System > Diagnostics > Services**. |

## Removing it

Uninstall `os-spng-agent` under **System > Firmware > Plugins**. That stops the satellite and deletes its configuration
`/usr/local/etc/spng/agent.conf` with the token. The settings stay in `/conf/config.xml`, like those of every
plugin, so a new install finds them again. An update of the plugin keeps the satellite running. To drop the package
source as well:

```sh
rm /usr/local/etc/pkg/repos/spng.conf /usr/local/etc/pkg/keys/spng.pub
pkg update
```

Then delete the satellite on the server; its token stops working with it.

## Limits

- amd64 only. OPNsense itself ships for amd64; an arm64 build of the plugin can follow when there is demand.
- The satellite measures from the firewall itself: the source address of a check is the address of the interface the
  route leaves through.
