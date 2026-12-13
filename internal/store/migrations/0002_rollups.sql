-- Condensed buckets per check and level. ranks holds the mean of every rank as little-endian float32,
-- ascending. median is NULL when nothing was answered in the bucket.
CREATE TABLE rollups (
    check_id       INTEGER NOT NULL REFERENCES checks(id) ON DELETE CASCADE,
    bucket_seconds INTEGER NOT NULL,
    at             INTEGER NOT NULL, -- start of the bucket, Unix time in milliseconds
    sent           INTEGER NOT NULL,
    loss           REAL    NOT NULL,
    median         REAL,
    ranks          BLOB    NOT NULL,
    PRIMARY KEY (check_id, bucket_seconds, at)
) WITHOUT ROWID;
