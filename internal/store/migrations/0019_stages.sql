-- Where the time of a round went: for every stage (lookup, connect, tls, ...) the median over the requests of the
-- round, in milliseconds, as a JSON object. Only checks that measure stages write rows; older rounds have none.
-- The rows are kept for retention.stage_days, shorter than the rounds, because they are only needed to see which
-- stage got slower.
CREATE TABLE round_stages (
    check_id INTEGER NOT NULL REFERENCES checks(id) ON DELETE CASCADE,
    at       INTEGER NOT NULL, -- Unix time in milliseconds, the same as rounds.at
    stages   TEXT    NOT NULL,
    PRIMARY KEY (check_id, at)
) WITHOUT ROWID;
