BEGIN;

CREATE TABLE users (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email text NOT NULL UNIQUE CHECK (email <> ''),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE broker_credentials (
    user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    broker text NOT NULL CHECK (broker <> ''),
    encrypted_credentials bytea NOT NULL CHECK (octet_length(encrypted_credentials) > 28),
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, broker)
);

COMMIT;
