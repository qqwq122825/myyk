-- P1 client schema completion; no identity or consent CHECK is relaxed.
CREATE TABLE IF NOT EXISTS events_p2026_11 PARTITION OF events
  FOR VALUES FROM ('2026-11-01') TO ('2026-12-01');
CREATE TABLE IF NOT EXISTS events_p2026_12 PARTITION OF events
  FOR VALUES FROM ('2026-12-01') TO ('2027-01-01');
CREATE OR REPLACE FUNCTION ensure_events_partition(at timestamptz) RETURNS void AS $$
DECLARE start_date date := date_trunc('month', at)::date; name text;
BEGIN
  name := 'events_p' || to_char(start_date,'YYYY_MM');
  EXECUTE format('CREATE TABLE IF NOT EXISTS %I PARTITION OF events FOR VALUES FROM (%L) TO (%L)',
                 name, start_date, start_date + interval '1 month');
END $$ LANGUAGE plpgsql;
SELECT ensure_events_partition(now());
SELECT ensure_events_partition(now() + interval '1 month');
ALTER TABLE devices ADD COLUMN IF NOT EXISTS app_version varchar(16);
ALTER TABLE devices ADD COLUMN IF NOT EXISTS abi varchar(16);
ALTER TABLE devices ADD COLUMN IF NOT EXISTS locale varchar(16);
ALTER TABLE devices ADD COLUMN IF NOT EXISTS apk_ref varchar(32);
CREATE INDEX IF NOT EXISTS devices_online_seen ON devices(last_seen_at DESC) WHERE online;
CREATE INDEX IF NOT EXISTS support_status ON support_sessions(status, expires_at);
