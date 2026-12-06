BEGIN;

ALTER TABLE jobs ADD COLUMN source_metadata jsonb
    CHECK (source_metadata IS NULL OR jsonb_typeof(source_metadata) = 'object');

CREATE TABLE job_imports (
    user_id uuid PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    source_url text NOT NULL,
    company text,
    metadata jsonb NOT NULL CHECK (jsonb_typeof(metadata) = 'object'),
    observed_at timestamptz NOT NULL DEFAULT now()
);

COMMIT;
