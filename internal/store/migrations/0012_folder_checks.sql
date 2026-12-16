-- Folders as host groups: a check on a folder is a template; every host below gets a row that copies it
-- (source_id). opt_out keeps the switch of the host; selection holds the paths of a host or folder.
ALTER TABLE targets ADD COLUMN selection TEXT NOT NULL DEFAULT '';
ALTER TABLE checks ADD COLUMN source_id INTEGER;
ALTER TABLE checks ADD COLUMN opt_out INTEGER NOT NULL DEFAULT 0;
CREATE INDEX checks_source ON checks(source_id);
-- One inherited row per host and folder check, also when two changes sync at the same time.
CREATE UNIQUE INDEX checks_inherited ON checks(target_id, source_id) WHERE source_id IS NOT NULL AND parent_id IS NULL;
