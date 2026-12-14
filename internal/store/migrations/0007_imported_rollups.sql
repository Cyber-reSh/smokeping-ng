-- Marks condensed buckets that were taken over from another tool (for example SmokePing's RRD files) instead of
-- being built from the rounds Smokeping-ng measured itself. The consolidation continues after the last bucket
-- it built itself and the import only fills the time before the first own measurement.
ALTER TABLE rollups ADD COLUMN imported INTEGER NOT NULL DEFAULT 0;
