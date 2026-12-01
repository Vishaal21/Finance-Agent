BEGIN;

ALTER TABLE conversation_turns
    DROP CONSTRAINT conversation_turns_question_check,
    ADD CONSTRAINT conversation_turns_question_check CHECK (char_length(question) BETWEEN 1 AND 500);

COMMIT;
