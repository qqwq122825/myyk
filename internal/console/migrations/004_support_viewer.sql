-- Old sessions did not have a confirmed viewer. Do not resume them on upgrade.
ALTER TABLE support_sessions
  ADD COLUMN viewer_until timestamptz NOT NULL DEFAULT 'epoch'::timestamptz;
