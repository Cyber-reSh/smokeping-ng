-- Trash: deleting a folder, a host or a check marks it with the time of the deletion (deleted_at, Unix time in
-- milliseconds; 0 means: not deleted). Nothing measures a marked item, and its measurements stay until it is deleted
-- for good. Only the item a person deleted is marked; what lies inside it is hidden through it.
ALTER TABLE targets ADD COLUMN deleted_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE checks ADD COLUMN deleted_at INTEGER NOT NULL DEFAULT 0;

-- An item in the trash does not take its name from a new one, nor the place of a row a folder hands to a host.
DROP INDEX targets_name_in_folder;
CREATE UNIQUE INDEX targets_name_in_folder ON targets (COALESCE(parent_id, 0), name COLLATE NOCASE) WHERE deleted_at = 0;
DROP INDEX checks_inherited;
CREATE UNIQUE INDEX checks_inherited ON checks(target_id, source_id) WHERE source_id IS NOT NULL AND parent_id IS NULL AND deleted_at = 0;

-- The folders, hosts and checks that are in use: not deleted and not inside anything that is.
CREATE VIEW live_targets AS
WITH RECURSIVE live(id) AS (
    SELECT id FROM targets WHERE parent_id IS NULL AND deleted_at = 0
    UNION ALL
    SELECT t.id FROM targets t JOIN live l ON t.parent_id = l.id WHERE t.deleted_at = 0
)
SELECT * FROM targets WHERE id IN (SELECT id FROM live);

CREATE VIEW live_checks AS
SELECT * FROM checks c
WHERE c.deleted_at = 0
  AND c.target_id IN (SELECT id FROM live_targets)
  AND (c.parent_id IS NULL OR c.parent_id IN (SELECT id FROM checks WHERE deleted_at = 0));
