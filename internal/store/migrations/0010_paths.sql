-- Paths: the ways a check measures its host. Path 1 is the server itself and always exists.
CREATE TABLE paths (
    id             INTEGER PRIMARY KEY,
    name           TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    kind           TEXT    NOT NULL CHECK (kind IN ('server', 'agent')),
    source_address TEXT    NOT NULL DEFAULT '',
    created_at     INTEGER NOT NULL
);
INSERT INTO paths (id, name, kind, source_address, created_at) VALUES (1, 'Server', 'server', '', CAST(strftime('%s', 'now') AS INTEGER) * 1000);

CREATE TABLE path_groups (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    created_at INTEGER NOT NULL
);

CREATE TABLE path_group_members (
    group_id INTEGER NOT NULL REFERENCES path_groups(id) ON DELETE CASCADE,
    path_id  INTEGER NOT NULL REFERENCES paths(id) ON DELETE CASCADE,
    PRIMARY KEY (group_id, path_id)
) WITHOUT ROWID;

-- A check is the row of the path Server. Every other chosen path has a row of its own that points at the check
-- (parent_id) and takes kind, settings and step from it. selection holds the chosen paths and groups as JSON;
-- empty means the path Server only. path_id has no REFERENCES clause because SQLite adds such a column only with
-- the default NULL; DeletePath removes the rows of a path itself.
ALTER TABLE checks ADD COLUMN parent_id INTEGER REFERENCES checks(id) ON DELETE CASCADE;
ALTER TABLE checks ADD COLUMN path_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE checks ADD COLUMN selection TEXT NOT NULL DEFAULT '';
CREATE INDEX checks_parent ON checks (parent_id);
CREATE INDEX checks_path ON checks (path_id);
