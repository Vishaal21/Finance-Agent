BEGIN;

ALTER TABLE users ADD COLUMN password_hash bytea;

COMMIT;
