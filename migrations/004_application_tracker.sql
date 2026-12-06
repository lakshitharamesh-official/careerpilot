BEGIN;

CREATE TABLE applications (
    user_id uuid,
    job_id uuid,
    status text NOT NULL DEFAULT 'saved'
        CHECK (status IN ('saved', 'applied', 'interviewing', 'offer', 'rejected')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, job_id),
    FOREIGN KEY (user_id, job_id) REFERENCES jobs ON DELETE CASCADE
);

COMMIT;
