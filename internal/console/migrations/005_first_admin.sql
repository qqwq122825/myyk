-- Keep the bootstrap identity, role and privileges fixed; choose its name once.
-- PostgreSQL generated the original table-level CHECK name in 001.
DO $migration$
DECLARE
    old_check name;
BEGIN
    SELECT conname INTO STRICT old_check
    FROM pg_constraint
    WHERE conrelid = 'users'::regclass AND contype = 'c'
      AND pg_get_constraintdef(oid) LIKE '%00000000-0000-0000-0000-000000000001%'
      AND pg_get_constraintdef(oid) LIKE '%username%'
      AND pg_get_constraintdef(oid) LIKE '%superadmin%';
    EXECUTE format('ALTER TABLE users DROP CONSTRAINT %I', old_check);
END
$migration$;

ALTER TABLE users ADD CONSTRAINT users_bootstrap_identity CHECK (
    (id = '00000000-0000-0000-0000-000000000001'::uuid AND role='superadmin'
        AND apk_id=1 AND expires_at IS NULL AND parent_id IS NULL AND enabled)
 OR (id <> '00000000-0000-0000-0000-000000000001'::uuid AND lower(username)<>'admin' AND apk_id>1)
);
