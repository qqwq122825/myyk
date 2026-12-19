-- Authorized MDM only: no keyboard, credentials, application overlays or remote commands.
ALTER TABLE devices ADD COLUMN device_uid varchar(64) UNIQUE;
ALTER TABLE devices ADD COLUMN device_token_hash char(64);
ALTER TABLE devices ADD COLUMN client_revoked boolean NOT NULL DEFAULT false;
ALTER TABLE devices ADD COLUMN last_seen_at timestamptz;
ALTER TABLE devices ADD COLUMN charging boolean NOT NULL DEFAULT false;
ALTER TABLE devices ADD COLUMN state jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE devices ADD COLUMN consent_policy text;
ALTER TABLE devices ADD COLUMN consent_at timestamptz;
ALTER TABLE devices ADD CONSTRAINT device_client_identity CHECK (
  (device_uid IS NULL AND device_token_hash IS NULL) OR
  (device_uid IS NOT NULL AND consent_policy='mdm-p1-v1' AND consent_at IS NOT NULL)
);

CREATE TABLE enrollments (
 id uuid PRIMARY KEY, owner_id uuid NOT NULL REFERENCES users(id),
 device_uid varchar(64) NOT NULL, token_hash char(64) NOT NULL UNIQUE,
 created_by uuid NOT NULL REFERENCES users(id), created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL, used_at timestamptz, revoked_at timestamptz
);
CREATE INDEX enrollments_owner ON enrollments(owner_id);

CREATE TABLE support_sessions (
 id uuid PRIMARY KEY, device_id text NOT NULL REFERENCES devices(id),
 requested_by uuid NOT NULL REFERENCES users(id), created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL,
 status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','consented','captured','denied')),
 token_hash char(64), consent_at timestamptz
);
CREATE INDEX support_device ON support_sessions(device_id,created_at DESC);
CREATE TABLE frames (
 id uuid PRIMARY KEY, device_id text NOT NULL REFERENCES devices(id),
 support_id uuid NOT NULL UNIQUE REFERENCES support_sessions(id),
 object_key text NOT NULL UNIQUE, sha256 char(64) NOT NULL, media_type text NOT NULL,
 bytes integer NOT NULL CHECK(bytes>0), captured_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);

-- Global event identity is independent of the monthly storage partition.
CREATE TABLE event_identities (
 device_id text NOT NULL REFERENCES devices(id), event_uid varchar(64) NOT NULL,
 received_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(device_id,event_uid)
);
CREATE TABLE events (
 device_id text NOT NULL REFERENCES devices(id), event_uid varchar(64) NOT NULL,
 kind text NOT NULL CHECK(kind IN ('agent_started','health_check')),
 at timestamptz NOT NULL, payload jsonb NOT NULL,
 received_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(received_at,device_id,event_uid)
) PARTITION BY RANGE(received_at);

CREATE TABLE client_idempotency (
 device_id text NOT NULL REFERENCES devices(id), route text NOT NULL CHECK(route IN ('frame','event')),
 key_hash char(64) NOT NULL, request_hash char(64) NOT NULL,
 response_status integer NOT NULL, response_data jsonb,
 created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL,
 PRIMARY KEY(device_id,route,key_hash)
);
CREATE INDEX client_idempotency_expiry ON client_idempotency(expires_at);
