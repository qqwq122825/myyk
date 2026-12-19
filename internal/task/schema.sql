CREATE TABLE yk_tasks (
 generation bigint GENERATED ALWAYS AS IDENTITY,
 scope text NOT NULL, key text NOT NULL, payload bytea NOT NULL,
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','running','done','failed','cancelled')),
 attempts integer NOT NULL DEFAULT 0 CHECK(attempts>=0), max_attempts integer NOT NULL CHECK(max_attempts>0),
 queued timestamptz NOT NULL DEFAULT now(), available timestamptz NOT NULL DEFAULT now(),
 lease_until timestamptz, PRIMARY KEY(scope,key)
);
CREATE INDEX yk_tasks_due ON yk_tasks(scope,available,key) WHERE state='pending';
CREATE INDEX yk_tasks_expiry ON yk_tasks(scope,lease_until) WHERE state='running';
CREATE INDEX yk_tasks_failed ON yk_tasks(scope) WHERE state='failed';
