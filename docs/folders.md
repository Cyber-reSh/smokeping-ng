# Folders

Checks on folders exist since version 0.16.0. Creating folders in the interface and a free order of folders and
hosts exist since version 0.20.0.

A folder groups hosts, and it can hand checks and places to every host inside, also to hosts in its subfolders. A
check is then set up once for a whole group of hosts: a ping for every customer router, `HTTPS /health` for every
web server. Each host measures it with its own address and keeps its own measurements, graph and alarms.

## Creating folders and subfolders

**New folder** in the sidebar opens a dialog with the **Name** of the folder and **Inside**, the folder it goes into:
**Top level** or any existing folder, shown with its path such as `Office / Floor 1`. On a folder page, **New
subfolder** opens the same dialog with that folder already chosen. The new folder comes last in the folder it goes
into, and its page opens.

A name must be unique among the items of one folder; a second `Floor 1` in `Office` is refused with a message that
names it. Folders also come from the [import](import.md), where a slash in the folder column creates subfolders.

## Order of folders and hosts

Folders and hosts keep the order you give them. The sidebar, the folder lists on the overview and the subfolders of a
folder page follow it. A new folder or host comes last in its folder.

- **Drag in the sidebar.** Drop an item on the upper or lower edge of another to put it before or after that one,
  also into another folder. Drop it on the middle of a folder to put it last inside that folder. A line or a tinted
  folder shows where it lands; a folder cannot go into itself or one of its subfolders.
- **Move up** and **Move down** in the **…** menu of a host or folder page move it one place within its folder. This
  works on a phone and with the keyboard too.
- **Move** in the same menu puts an item into another folder, as the last one there.

The hosts on a folder page stay sorted by state, the worst on top, because that list answers what needs attention.

Up to version 0.19 the tree showed folders first and then hosts by name. The update keeps exactly that order as the
starting point.

## Adding a check to a folder

Open the folder and use **Add check** under **Checks for every host in this folder**. The form is the same as on a
host. The test button is missing, because a folder has no address of its own; test the check on one of its hosts.

The row of a folder check has no graph and says on how many hosts it measures. **Edit** changes the check for every
host at once, **Active** switches it off or on for all of them, **Delete** in its menu **⋯** moves it to the
[trash](trash.md).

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
- Deleting a check of a folder stops it on every host in the same way. The check of the folder waits in the
  [trash](trash.md) with its measurements on every host; **Delete** at the check of a single host moves that one there.
- Deleting a folder moves it to the trash together with the hosts inside. Restoring it brings back their measurements.

## Places of hosts and folders

When there is more than the place **Server** (see [places.md](places.md)), a host shows **Where this host is measured from** and a
folder the same for the hosts in this folder. The places chosen there apply to every check that has no places of its
own. The order is:

1. the places of the check (for an inherited check, the places of its check on the folder),
2. the places of the host,
3. the places of the nearest folder above that has places,
4. the place Server.

The tick **Use the places of the host** in the form of a check, and **Use the places of the folder above** on a host
or folder, follows the next level. While it is ticked, the list shows the places that hold there.

## API

All paths need a signed-in session.

| Method and path | What it does |
|---|---|
| `POST /api/v1/targets` | `{"kind": "folder", "name": "Floor 2", "parentId": 3}` creates a folder; `parentId` 0 or missing means the top level. The new item comes last. |
| `PATCH /api/v1/targets/{id}` | `"index": 0` puts the item at this place in its folder, counted from 0; an index past the end puts it last. With `"parentId"` as well, the item moves into that folder at that place. A negative index answers `400` with code `invalid_index`. `"parentId"` alone moves the item to the end of that folder. |
| `POST /api/v1/targets/{id}/checks` | Takes a folder as well as a host. A check on a folder measures on every host below it. |
| `PATCH /api/v1/targets/{id}` | Takes `"selection": {"paths": [1, 2], "groups": [5]}` for the places of a host or folder; `null` follows the folder above. |
| `PATCH /api/v1/checks/{id}` | `"selection": null` lets a check follow its host and folders. An inherited check takes only `enabled`; anything else answers `409` with code `check_inherited` and names the folder. |
| `DELETE /api/v1/checks/{id}` | An inherited check answers `409` with code `check_inherited` while its folder still hands it down. |

`GET /api/v1/targets` lists every target with `publicId` (the short random ID in the address of its page), `position`,
its place in its folder counted from 0, in the stored order, and with `selection`. The API itself keeps using the
number `id`. Every check comes with:

- `selection`: its own places, missing when it follows,
- `effectiveSelection`: the places it measures from,
- `sourceId` and `inheritedFrom` (`checkId`, `targetId`, `name`) for an inherited check,
- `inheritedEnded` when the folder no longer hands it down,
- `optOut` when the host switched it off.

A check on a folder has an empty `paths` list, because it measures nothing itself.
