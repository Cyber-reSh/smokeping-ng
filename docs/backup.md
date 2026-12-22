# Copies of the database

Everything Smokeping-ng knows lives in the data folder (setting `data.dir`): the database `spng.db` with hosts,
checks, measurements, alarms and settings, and the key file `secret.key` that opens the sealed values such as the
addresses of notification channels. A copy is only complete with both files.

## What the server does on its own

The server makes a copy whenever the newest one is older than `backup.interval_hours` (default 24), the first one
shortly after its first start. It keeps the newest `backup.keep` copies (default 7) and removes the older ones.

Each copy is a folder in `backup.dir` (default `backups` inside the data folder) named after its time in UTC, for
example `backups/spng-20261222-060000`, with the two files `spng.db` and `secret.key`. The copy is taken while the
server keeps measuring, and it is consistent: it holds the state of one moment. A copy needs about as much space as
the database itself.

When a copy fails, for example because the disk is full, the web interface and `GET /healthz` say so, the server
tries again after `backup.retry_minutes` (default 60), and after `health.notify_after_minutes` the notification
channels hear about it.

!!! warning "A copy on the same disk does not survive the loss of that disk"
    The copies in the data folder protect against a damaged database, a failed update and a mistake. Copy the folder
    `backups` to another machine as well, for example with a nightly `rsync` or the backup of the host, or point
    `backup.dir` at a mounted folder of another machine.

## A copy on demand

```sh
spng backup
```

makes a copy at once, removes the copies beyond `backup.keep` and prints where the copy is. It works while the
server runs. Run it before an update.

| Installation | Command |
|---|---|
| Docker | `docker exec spng spng backup` |
| Service on Linux | `sudo -u spng spng backup --config /etc/spng/spng.conf` |

The folder and the number of copies come from the settings. For one run they can be set through the environment,
for example `SPNG_BACKUP_DIR=/mnt/nas/spng spng backup`.

## Going back to a copy

1. Stop the server.
2. In the data folder, remove `spng.db-wal` and `spng.db-shm` if they exist, and move the current `spng.db` aside.
3. Put `spng.db` and `secret.key` of the copy into the data folder.
4. Start the server. Use the version that made the copy or a newer one; a newer version upgrades the database when
   it starts.

Measurements between the time of the copy and now are not in it.

## Settings

| Setting | Default | What it does |
|---|---|---|
| `backup.dir` | `backups` | The folder for the copies. A relative path lies in the data folder. |
| `backup.interval_hours` | 24 | The server makes a copy when the newest is older than this. 0 makes none; `spng backup` still works. |
| `backup.keep` | 7 | How many copies stay. |
| `backup.retry_minutes` | 60 | Wait after a failed copy. |
