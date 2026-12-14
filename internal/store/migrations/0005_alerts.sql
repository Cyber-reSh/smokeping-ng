-- Alert rules say when a check counts as in trouble: a measured value stays beyond a limit for some rounds in a row.
CREATE TABLE alert_rules (
    id           INTEGER PRIMARY KEY,
    name         TEXT    NOT NULL,
    target_id    INTEGER REFERENCES targets(id) ON DELETE CASCADE, -- NULL: every host
    metric       TEXT    NOT NULL CHECK (metric IN ('loss', 'median')),
    raise_above  REAL    NOT NULL,
    raise_rounds INTEGER NOT NULL,
    clear_below  REAL    NOT NULL,
    clear_rounds INTEGER NOT NULL,
    enabled      INTEGER NOT NULL DEFAULT 1,
    created_at   INTEGER NOT NULL
);

-- The alarms that are active right now, one row per rule and check. They survive a restart.
CREATE TABLE alert_states (
    rule_id  INTEGER NOT NULL REFERENCES alert_rules(id) ON DELETE CASCADE,
    check_id INTEGER NOT NULL REFERENCES checks(id) ON DELETE CASCADE,
    since    INTEGER NOT NULL, -- Unix time in milliseconds
    value    REAL    NOT NULL,
    message  TEXT    NOT NULL,
    PRIMARY KEY (rule_id, check_id)
) WITHOUT ROWID;

-- The history of alarms that started and ended. Names are copied, so the history stays readable
-- after a rule or an endpoint is deleted.
CREATE TABLE alert_events (
    id          INTEGER PRIMARY KEY,
    at          INTEGER NOT NULL, -- Unix time in milliseconds
    kind        TEXT    NOT NULL CHECK (kind IN ('raised', 'cleared')),
    rule_id     INTEGER NOT NULL,
    rule_name   TEXT    NOT NULL,
    target_id   INTEGER NOT NULL,
    target_name TEXT    NOT NULL,
    value       REAL    NOT NULL,
    message     TEXT    NOT NULL
);

CREATE INDEX alert_events_at ON alert_events (at);
