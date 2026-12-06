BEGIN;

CREATE TABLE interview_answers (
    user_id uuid,
    resume_version_id uuid,
    question_index smallint CHECK (question_index BETWEEN 0 AND 2),
    answer text NOT NULL CHECK (char_length(answer) BETWEEN 1 AND 4000),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, resume_version_id, question_index),
    FOREIGN KEY (user_id, resume_version_id) REFERENCES resume_versions ON DELETE CASCADE
);

COMMIT;
