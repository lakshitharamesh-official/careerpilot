BEGIN;

ALTER TABLE users ALTER COLUMN password_hash DROP NOT NULL;

CREATE TABLE linkedin_accounts (
    user_id uuid PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    subject text NOT NULL UNIQUE,
    display_name text,
    connected_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE linkedin_oauth_flows (
    state_hash bytea PRIMARY KEY,
    browser_hash bytea NOT NULL,
    nonce text NOT NULL,
    verifier text NOT NULL,
    owner_id uuid REFERENCES users ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX linkedin_oauth_flows_expiry_idx ON linkedin_oauth_flows (expires_at);

COMMIT;
