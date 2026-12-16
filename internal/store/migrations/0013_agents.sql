-- Agents: a path of the kind agent measures from another place. Only the SHA-256 hash of its token is kept.
ALTER TABLE paths ADD COLUMN token_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE paths ADD COLUMN allow_credentials INTEGER NOT NULL DEFAULT 0;
ALTER TABLE paths ADD COLUMN last_seen INTEGER NOT NULL DEFAULT 0;
ALTER TABLE paths ADD COLUMN agent_version TEXT NOT NULL DEFAULT '';
ALTER TABLE paths ADD COLUMN agent_problem TEXT NOT NULL DEFAULT '';
ALTER TABLE paths ADD COLUMN offline INTEGER NOT NULL DEFAULT 0;
CREATE INDEX paths_token ON paths (token_hash) WHERE token_hash <> '';
