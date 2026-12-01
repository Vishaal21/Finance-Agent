BEGIN;

CREATE TABLE conversation_turns (
    user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    conversation_id uuid NOT NULL,
    turn_id uuid NOT NULL,
    sequence bigint GENERATED ALWAYS AS IDENTITY,
    question text NOT NULL CHECK (char_length(question) BETWEEN 1 AND 200),
    research jsonb,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, conversation_id, turn_id)
);

CREATE INDEX conversation_turns_order ON conversation_turns (user_id, conversation_id, sequence);

COMMIT;
