-- Public ID of a folder or host: a short random text for the address in the browser (/targets/<public_id>), so
-- that links do not show the internal number. Existing rows get theirs when the store opens.
ALTER TABLE targets ADD COLUMN public_id TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX targets_public_id ON targets (public_id) WHERE public_id <> '';
