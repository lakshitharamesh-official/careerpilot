BEGIN;

ALTER TABLE resume_versions
    ADD CONSTRAINT resume_versions_job_identity UNIQUE (user_id, job_id, id);

ALTER TABLE applications
    ADD COLUMN resume_version_id uuid,
    ADD COLUMN notes text NOT NULL DEFAULT '' CHECK (char_length(notes) <= 4000),
    ADD COLUMN next_action_on date,
    ADD CONSTRAINT applications_resume_version_owner
        FOREIGN KEY (user_id, job_id, resume_version_id)
        REFERENCES resume_versions (user_id, job_id, id)
        ON DELETE SET NULL (resume_version_id);

COMMIT;
