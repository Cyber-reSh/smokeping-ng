-- An alert rule can look at one kind of check only (icmp, tcp, http or dns). Empty means every kind.
-- The rules that exist before this step were written for pings and keep watching pings only.
ALTER TABLE alert_rules ADD COLUMN check_kind TEXT NOT NULL DEFAULT '';
UPDATE alert_rules SET check_kind = 'icmp';
