BEGIN;

CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email text NOT NULL UNIQUE CHECK (email <> '' AND email = lower(btrim(email))),
    password_hash text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at)
);
CREATE INDEX sessions_user_idx ON sessions (user_id);
CREATE INDEX sessions_expiry_idx ON sessions (expires_at);

CREATE TABLE candidate_profiles (
    user_id uuid PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    display_name text,
    headline text,
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE profile_sources (
    user_id uuid REFERENCES candidate_profiles ON DELETE CASCADE,
    id uuid DEFAULT gen_random_uuid(),
    kind text NOT NULL CHECK (kind IN ('resume', 'linkedin', 'github', 'manual')),
    source_url text,
    draft jsonb CHECK (jsonb_typeof(draft) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, id)
);

CREATE TABLE resumes (
    user_id uuid,
    id uuid DEFAULT gen_random_uuid(),
    source_id uuid NOT NULL,
    storage_key text NOT NULL UNIQUE,
    filename text NOT NULL,
    media_type text NOT NULL CHECK (media_type IN (
        'application/pdf',
        'application/vnd.openxmlformats-officedocument.wordprocessingml.document'
    )),
    extracted_text text NOT NULL CHECK (btrim(extracted_text) <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, id),
    UNIQUE (user_id, source_id),
    FOREIGN KEY (user_id, source_id)
        REFERENCES profile_sources ON DELETE CASCADE
);

CREATE TABLE skills (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    canonical_name text NOT NULL CHECK (btrim(canonical_name) <> '')
);
CREATE UNIQUE INDEX skills_name_idx ON skills (lower(btrim(canonical_name)));

CREATE TABLE candidate_skills (
    user_id uuid,
    skill_id uuid REFERENCES skills,
    source_id uuid NOT NULL,
    evidence text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, skill_id),
    FOREIGN KEY (user_id, source_id) REFERENCES profile_sources ON DELETE CASCADE
);
CREATE INDEX candidate_skills_source_idx ON candidate_skills (user_id, source_id);
CREATE INDEX candidate_skills_skill_idx ON candidate_skills (skill_id);

CREATE TABLE experiences (
    user_id uuid,
    id uuid DEFAULT gen_random_uuid(),
    source_id uuid NOT NULL,
    employer text,
    title text NOT NULL,
    started_on date,
    ended_on date CHECK (ended_on >= started_on),
    description text,
    evidence text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, id),
    FOREIGN KEY (user_id, source_id) REFERENCES profile_sources ON DELETE CASCADE
);
CREATE INDEX experiences_source_idx ON experiences (user_id, source_id);

CREATE TABLE education (
    user_id uuid,
    id uuid DEFAULT gen_random_uuid(),
    source_id uuid NOT NULL,
    institution text NOT NULL,
    credential text,
    field_of_study text,
    started_on date,
    ended_on date CHECK (ended_on >= started_on),
    evidence text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, id),
    FOREIGN KEY (user_id, source_id) REFERENCES profile_sources ON DELETE CASCADE
);
CREATE INDEX education_source_idx ON education (user_id, source_id);

CREATE TABLE projects (
    user_id uuid,
    id uuid DEFAULT gen_random_uuid(),
    source_id uuid NOT NULL,
    name text NOT NULL,
    description text,
    url text,
    evidence text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, id),
    FOREIGN KEY (user_id, source_id) REFERENCES profile_sources ON DELETE CASCADE
);
CREATE INDEX projects_source_idx ON projects (user_id, source_id);

CREATE TABLE jobs (
    user_id uuid REFERENCES users ON DELETE CASCADE,
    id uuid DEFAULT gen_random_uuid(),
    title text,
    company text,
    description text NOT NULL CHECK (btrim(description) <> ''),
    source_url text,
    source_observed_at timestamptz NOT NULL DEFAULT now(),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, id)
);
CREATE INDEX jobs_recent_idx ON jobs (user_id, created_at DESC, id DESC);

CREATE TABLE job_skills (
    user_id uuid,
    job_id uuid,
    skill_id uuid REFERENCES skills,
    priority text NOT NULL CHECK (priority IN ('required', 'preferred')),
    evidence text NOT NULL,
    PRIMARY KEY (user_id, job_id, skill_id),
    FOREIGN KEY (user_id, job_id) REFERENCES jobs ON DELETE CASCADE
);
CREATE INDEX job_skills_skill_idx ON job_skills (skill_id);

CREATE TABLE job_matches (
    user_id uuid,
    id uuid DEFAULT gen_random_uuid(),
    job_id uuid NOT NULL,
    job_version bigint NOT NULL CHECK (job_version > 0),
    profile_revision bigint NOT NULL CHECK (profile_revision >= 0),
    rules_version text NOT NULL,
    score smallint CHECK (score BETWEEN 0 AND 100),
    explanation jsonb NOT NULL CHECK (jsonb_typeof(explanation) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, id),
    UNIQUE (user_id, job_id, job_version, profile_revision, rules_version),
    FOREIGN KEY (user_id, job_id) REFERENCES jobs ON DELETE CASCADE
);

COMMIT;
