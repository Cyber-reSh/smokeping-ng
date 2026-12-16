-- Order of the items in a folder: folders and hosts keep the place their users give them.
-- Existing items start in the order the tree showed so far: folders first, then by name.
ALTER TABLE targets ADD COLUMN position INTEGER NOT NULL DEFAULT 0;
UPDATE targets SET position = (
  SELECT r.n FROM (
    SELECT id, ROW_NUMBER() OVER (PARTITION BY COALESCE(parent_id, 0) ORDER BY kind = 'host', name COLLATE NOCASE, id) - 1 AS n
    FROM targets
  ) AS r WHERE r.id = targets.id
);
CREATE INDEX targets_order ON targets (COALESCE(parent_id, 0), position);
