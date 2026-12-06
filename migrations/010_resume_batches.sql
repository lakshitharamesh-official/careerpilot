BEGIN;

CREATE INDEX jobs_source_lookup_idx ON jobs (user_id, source_url) WHERE source_url IS NOT NULL;

CREATE TABLE resume_batches (
    user_id uuid,
    id uuid DEFAULT gen_random_uuid(),
    resume_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, id),
    FOREIGN KEY (user_id, resume_id) REFERENCES resumes ON DELETE CASCADE
);

CREATE TABLE resume_batch_items (
    user_id uuid,
    id uuid DEFAULT gen_random_uuid(),
    batch_id uuid NOT NULL,
    job_id uuid NOT NULL,
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'completed', 'failed')),
    attempts smallint NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 3),
    available_at timestamptz NOT NULL DEFAULT now(),
    lease_id uuid,
    lease_expires_at timestamptz,
    message text,
    version_id uuid,
    PRIMARY KEY (user_id, id),
    UNIQUE (user_id, batch_id, job_id),
    FOREIGN KEY (user_id, batch_id) REFERENCES resume_batches ON DELETE CASCADE,
    FOREIGN KEY (user_id, job_id) REFERENCES jobs ON DELETE CASCADE,
    FOREIGN KEY (user_id, job_id, version_id) REFERENCES resume_versions (user_id, job_id, id)
        ON DELETE SET NULL (version_id),
    CHECK ((state = 'running') = (lease_id IS NOT NULL AND lease_expires_at IS NOT NULL))
);
CREATE TABLE resume_batch_limits (
    provider text PRIMARY KEY,
    blocked_until timestamptz NOT NULL
);

CREATE INDEX resume_batch_queue_idx ON resume_batch_items (available_at, id) WHERE state = 'queued';
CREATE INDEX resume_batch_lease_idx ON resume_batch_items (lease_expires_at) WHERE state = 'running';

COMMIT;
