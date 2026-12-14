CREATE TABLE targets (
    id         INTEGER PRIMARY KEY,
    parent_id  INTEGER REFERENCES targets(id) ON DELETE CASCADE,
    kind       TEXT    NOT NULL CHECK (kind IN ('folder', 'host')),
    name       TEXT    NOT NULL,
    address    TEXT    NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);

-- Names are unique per folder, ignoring case. The root has no parent row, so NULL maps to 0.
CREATE UNIQUE INDEX targets_name_in_folder ON targets (COALESCE(parent_id, 0), name COLLATE NOCASE);

CREATE TABLE checks (
    id           INTEGER PRIMARY KEY,
    target_id    INTEGER NOT NULL REFERENCES targets(id) ON DELETE CASCADE,
    kind         TEXT    NOT NULL,
    step_seconds INTEGER NOT NULL DEFAULT 0, -- 0 means: use the setting check.step_seconds
    enabled      INTEGER NOT NULL DEFAULT 1,
    settings     TEXT    NOT NULL DEFAULT '{}'
);

CREATE INDEX checks_target ON checks (target_id);

-- One measurement round. rtts holds the answered round-trip times in milliseconds as
-- little-endian float32, sorted ascending. Lost packets are sent minus the number of values.
CREATE TABLE rounds (
    check_id INTEGER NOT NULL REFERENCES checks(id) ON DELETE CASCADE,
    at       INTEGER NOT NULL, -- Unix time in milliseconds
    sent     INTEGER NOT NULL,
    rtts     BLOB    NOT NULL,
    PRIMARY KEY (check_id, at)
) WITHOUT ROWID;
