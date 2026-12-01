BEGIN;

ALTER TABLE users ADD COLUMN username text CHECK (username ~ '^[A-Za-z][A-Za-z0-9_-]{1,39}$');
CREATE UNIQUE INDEX users_username_lower_idx ON users (lower(username));

COMMIT;
