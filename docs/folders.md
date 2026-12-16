# Checks and paths on folders

Checks on folders exist since version @@VERSION@@.

A folder groups hosts, and it can hand checks and paths to every host inside, also to hosts in its subfolders. A
check is then set up once for a whole group of hosts: a ping for every customer router, `HTTPS /health` for every
web server. Each host measures it with its own address and keeps its own measurements, graph and alarms.

## Adding a check to a folder

Open the folder and use **Add check** under **Checks for every host in this folder**. The form is the same as on a
host. The test button is missing, because a folder has no address of its own; test the check on one of its hosts.

The row of a folder check has no graph and says on how many hosts it measures. **Edit** changes the check for every
host at once, **Active** switches it off or on for all of them, **Delete** removes it from the folder.

## On the host

A host shows an inherited check like its own, with the line **From folder Customers** as a link to the folder.
Settings and step come from the folder and are changed there. On the host the check can only be switched off with
**Active on this host**; it stays off for this host when the folder check changes later.

Which check measures when two are alike: checks are alike when they have the same kind and the same name in the list of checks,
for example `Ping` or `HTTPS /health`.

1. An own check of the host wins.
2. Else the check of the nearest folder above the host.
3. Else the check of a folder further up.

The checks that lose stay switched off on the host.

## Moving hosts and deleting folder checks

- A host that moves into a folder gets the checks of that folder at once.
- A new host added or imported into a folder gets no own check where the folder brings one of the same kind and
  name; the proposed ping, for example, comes from the folder then.
- A host that leaves a folder stops measuring its checks. The checks stay with their measurements and say
  **No longer inherited from the folder.** Moving the host back continues on the same checks.
- Deleting a check of a folder stops it on every host in the same way. **Delete** at the check of a host removes the
  measurements there.
- Deleting a folder deletes the hosts inside with everything they measured.

## Paths of hosts and folders

When there is more than the path **Server** (see [paths.md](paths.md)), a host shows **Paths of this host** and a
folder **Paths of the hosts in this folder**. The paths chosen there apply to every check that has no paths of its
own. The order is:

1. the paths of the check (for an inherited check, the paths of its check on the folder),
2. the paths of the host,
3. the paths of the nearest folder above that has paths,
4. the path Server.

The tick **Use the paths of the host** in the form of a check, and **Use the paths of the folder above** on a host
or folder, follows the next level. While it is ticked, the list shows the paths that hold there.

## API

All paths need a signed-in session.

| Method and path | What it does |
|---|---|
| `POST /api/v1/targets/{id}/checks` | Takes a folder as well as a host. A check on a folder measures on every host below it. |
| `PATCH /api/v1/targets/{id}` | Takes `"selection": {"paths": [1, 2], "groups": [5]}` for the paths of a host or folder; `null` follows the folder above. |
| `PATCH /api/v1/checks/{id}` | `"selection": null` lets a check follow its host and folders. An inherited check takes only `enabled`; anything else answers `409` with code `check_inherited` and names the folder. |
| `DELETE /api/v1/checks/{id}` | An inherited check answers `409` with code `check_inherited` while its folder still hands it down. |

`GET /api/v1/targets` lists every target with `selection` and every check with:

- `selection`: its own paths, missing when it follows,
- `effectiveSelection`: the paths it measures over,
- `sourceId` and `inheritedFrom` (`checkId`, `targetId`, `name`) for an inherited check,
- `inheritedEnded` when the folder no longer hands it down,
- `optOut` when the host switched it off.

A check on a folder has an empty `paths` list, because it measures nothing itself.
