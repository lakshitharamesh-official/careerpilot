BEGIN;

CREATE TABLE resume_documents (
    user_id uuid,
    resume_id uuid,
    content bytea NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 5242880),
    PRIMARY KEY (user_id, resume_id),
    FOREIGN KEY (user_id, resume_id) REFERENCES resumes ON DELETE CASCADE
);

CREATE INDEX resumes_recent_idx ON resumes (user_id, created_at DESC, id DESC);

COMMIT;
