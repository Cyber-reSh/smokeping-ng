-- A trace remembers the path it measured over. Traces from before this step measured from the server.
ALTER TABLE traces ADD COLUMN path_id INTEGER NOT NULL DEFAULT 1;
