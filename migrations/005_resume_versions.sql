BEGIN;

CREATE TABLE resume_versions (
    id uuid DEFAULT gen_random_uuid(),
    user_id uuid,
    resume_id uuid NOT NULL,
    job_id uuid NOT NULL,
    job_version bigint NOT NULL CHECK (job_version > 0),
    job_title text NOT NULL,
    content text NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 262144),
    content_hash bytea NOT NULL,
    report jsonb NOT NULL CHECK (jsonb_typeof(report) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, id),
    UNIQUE (user_id, resume_id, job_id, job_version, content_hash),
    FOREIGN KEY (user_id, resume_id) REFERENCES resumes ON DELETE CASCADE,
    FOREIGN KEY (user_id, job_id) REFERENCES jobs ON DELETE CASCADE
);
CREATE INDEX resume_versions_recent_idx ON resume_versions (user_id, resume_id, created_at DESC, id DESC);
CREATE INDEX resume_versions_job_idx ON resume_versions (user_id, job_id);

COMMIT;
