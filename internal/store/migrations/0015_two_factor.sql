-- Two-step sign-in with an authenticator app (TOTP, RFC 6238).
-- totp_key and totp_pending hold the key sealed with the key file (security.key_file); empty means none.
-- totp_pending is a new app that waits for its first code until totp_pending_until (Unix milliseconds).
-- totp_last_step is the newest time step a code was accepted for, so that no code works twice.
ALTER TABLE users ADD COLUMN totp_key TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN totp_pending TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN totp_pending_until INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN totp_last_step INTEGER NOT NULL DEFAULT 0;

-- Recovery codes for a lost app. Only a SHA-256 of each code is stored; used_at is 0 while the code is unused.
CREATE TABLE recovery_codes (
    user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash TEXT    NOT NULL,
    used_at   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, code_hash)
) WITHOUT ROWID;
