-- Traces record the path to a host: the routers on the way with their loss and round trip times. A trace belongs
-- to a host and goes away with it. alert_event_id names the alarm that started the trace; 0 stands for a trace
-- that a person asked for. The hops are kept as JSON because they are always read and shown together.
CREATE TABLE traces (
    id             INTEGER PRIMARY KEY,
    target_id      INTEGER NOT NULL REFERENCES targets(id) ON DELETE CASCADE,
    alert_event_id INTEGER NOT NULL DEFAULT 0,
    at             INTEGER NOT NULL, -- Unix time in milliseconds
    source         TEXT    NOT NULL CHECK (source IN ('alarm', 'manual')),
    address        TEXT    NOT NULL,
    status         TEXT    NOT NULL CHECK (status IN ('done', 'failed')),
    error          TEXT    NOT NULL DEFAULT '',
    reached        INTEGER NOT NULL DEFAULT 0,
    hops           TEXT    NOT NULL
);

CREATE INDEX traces_target_at ON traces (target_id, at);
CREATE INDEX traces_event ON traces (alert_event_id) WHERE alert_event_id > 0;
CREATE INDEX traces_at ON traces (at);
