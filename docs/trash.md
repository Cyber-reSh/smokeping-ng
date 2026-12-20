# Trash

The trash exists since version @@VERSION@@.

A folder, host or check you delete goes to the trash. It is no longer measured, raises no alarm and disappears from
the sidebar, the overview and the graphs. Its settings, alert rules and measurements stay.

## Restoring

Open **Trash** in the sidebar and press **Restore** on the entry. It returns to the folder or host it came from, with
its measurements, and measures again. A check that was switched off before stays switched off. The measurements have
a gap for the time the entry spent in the trash.

- A folder brings back everything that was inside when it was deleted. Entries deleted earlier on their own keep
  their own line in the trash.
- When the folder or host an entry belongs to is in the trash too, restore that one first; the entry says which.
- When the name of a folder or host is taken in the meantime, the restored one gets a number, for example `router (2)`.
- A check of a folder that was added again in the meantime cannot be restored over the new one. The message says so.

## Deleting for good

**Delete for good** removes one entry with its measurements, **Empty trash** all of them. Both ask first and cannot be
undone.

Entries stay until you delete them. With the setting `trash.keep_days` the server deletes entries on its own once they
are older.

| Setting | Default | What it does |
|---|---|---|
| `trash.keep_days` | 0 | Days an entry stays in the trash before the server deletes it with its measurements. 0 to 3650; 0 keeps entries until you delete them. |

Deleting a path or a path group is not covered by the trash: a path goes at once, with its measurements.

## Going back to an earlier version

A version before @@VERSION@@ does not know the trash and would measure and show the entries in it again. Restore the
backup of the data directory taken before the update instead of only switching the image.

## API

| Method and path | What it does |
|---|---|
| `GET /api/v1/trash` | `{"entries": […], "keepDays": 0}`. Each entry has `kind` (`folder`, `host` or `check`), `id`, `name`, `deletedAt`, `location` and, when something above it is in the trash, `blockedBy`. |
| `POST /api/v1/trash/targets/{id}/restore` | Restores a folder or host and answers with `target`. |
| `POST /api/v1/trash/checks/{id}/restore` | Restores a check. |
| `DELETE /api/v1/trash/targets/{id}` | Deletes a folder or host for good. |
| `DELETE /api/v1/trash/checks/{id}` | Deletes a check for good. |
| `DELETE /api/v1/trash` | Empties the trash and answers `{"removed": 3}`. |

Error codes: `not_in_trash` (404), `restore_blocked` (409), `restore_replaced` (409).
