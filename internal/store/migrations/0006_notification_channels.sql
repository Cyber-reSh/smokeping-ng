-- Channels carry alarms to people: one address of a messaging or mail service each. The address holds tokens and
-- passwords, so it is stored sealed (encrypted); the program unseals it only when it sends.
CREATE TABLE notification_channels (
    id          INTEGER PRIMARY KEY,
    name        TEXT    NOT NULL,
    scheme      TEXT    NOT NULL, -- the kind of service, for example ntfy or telegram; not secret
    url_sealed  TEXT    NOT NULL,
    enabled     INTEGER NOT NULL DEFAULT 1,
    send_ended  INTEGER NOT NULL DEFAULT 1, -- also send a message when an alarm ends
    created_at  INTEGER NOT NULL,
    last_at     INTEGER,                    -- Unix time in milliseconds of the latest delivery attempt
    last_ok     INTEGER,
    last_error  TEXT    NOT NULL DEFAULT ''
);
