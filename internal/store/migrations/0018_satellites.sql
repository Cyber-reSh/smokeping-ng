-- The agent is called satellite and the setting paths.test_address belongs to the uplinks: saved settings move to the
-- new names. A value already saved under a new name stays.
UPDATE OR IGNORE settings SET key = 'satellite.' || substr(key, 7) WHERE key LIKE 'agent.%';
DELETE FROM settings WHERE key LIKE 'agent.%';
UPDATE OR IGNORE settings SET key = 'uplink.test_address' WHERE key = 'paths.test_address';
DELETE FROM settings WHERE key = 'paths.test_address';
UPDATE OR IGNORE settings SET key = 'alerts.place_settle_seconds' WHERE key = 'alerts.path_settle_seconds';
DELETE FROM settings WHERE key = 'alerts.path_settle_seconds';
