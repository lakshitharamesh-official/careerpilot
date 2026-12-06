BEGIN;

ALTER TABLE candidate_profiles
ADD COLUMN experience_months integer CHECK (experience_months BETWEEN 0 AND 720);

COMMIT;
