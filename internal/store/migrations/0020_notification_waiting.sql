-- Notifications that have not reached their channel yet. A message is written here before its first attempt and
-- removed after the delivery, so a channel that cannot be reached and a restart of the server lose nothing. After
-- a failed attempt next_at holds the time of the next one. Rows older than notify.waiting_keep_hours are given up.
CREATE TABLE notification_waiting (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    channel_id INTEGER NOT NULL REFERENCES notification_channels(id) ON DELETE CASCADE,
    kind       TEXT    NOT NULL, -- raised or cleared, as in alert_events
    title      TEXT    NOT NULL,
    body       TEXT    NOT NULL,
    created_at INTEGER NOT NULL, -- Unix time in milliseconds
    tries      INTEGER NOT NULL DEFAULT 0,
    next_at    INTEGER NOT NULL
);
CREATE INDEX notification_waiting_channel ON notification_waiting(channel_id, id);
