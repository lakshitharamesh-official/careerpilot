package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

var errStale = errors.New("profile or job changed")

type job struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Source      *jobSource `json:"source,omitempty"`
}

type snapshot struct {
	Description string
	Version     int64
	Revision    int64
	Skills      []string
	Previous    []byte
}

func (h *Handler) snapshot(ctx context.Context, owner, id string) (snapshot, error) {
	var data snapshot
	var skills []byte
	err := h.db.QueryRowContext(ctx, `
		SELECT j.description, j.version, p.revision,
			COALESCE((SELECT jsonb_agg(s.canonical_name)
			  FROM candidate_skills cs JOIN skills s ON s.id = cs.skill_id WHERE cs.user_id = p.user_id), '[]'::jsonb),
			(SELECT m.explanation FROM job_matches m
			 WHERE m.user_id = j.user_id AND m.job_id = j.id AND m.job_version = j.version
			   AND m.rules_version = $3 ORDER BY m.profile_revision DESC LIMIT 1)
		FROM jobs j JOIN candidate_profiles p ON p.user_id = j.user_id
		WHERE j.user_id = $1 AND j.id = $2`, owner, id, rulesVersion).
		Scan(&data.Description, &data.Version, &data.Revision, &skills, &data.Previous)
	if err != nil {
		return snapshot{}, err
	}
	return data, json.Unmarshal(skills, &data.Skills)
}

func (h *Handler) saveMatch(ctx context.Context, owner, id string, data snapshot, result matchResult) (json.RawMessage, bool, error) {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()

	var revision, version int64
	err = tx.QueryRowContext(ctx, "SELECT revision FROM candidate_profiles WHERE user_id = $1 FOR SHARE", owner).Scan(&revision)
	if err != nil {
		return nil, false, err
	}
	err = tx.QueryRowContext(ctx, "SELECT version FROM jobs WHERE user_id = $1 AND id = $2 FOR UPDATE", owner, id).Scan(&version)
	if err != nil {
		return nil, false, err
	}
	if revision != data.Revision || version != data.Version {
		return nil, false, errStale
	}

	var raw json.RawMessage
	err = tx.QueryRowContext(ctx, `
		SELECT explanation FROM job_matches
		WHERE user_id = $1 AND job_id = $2 AND job_version = $3 AND profile_revision = $4 AND rules_version = $5`,
		owner, id, version, revision, rulesVersion).Scan(&raw)
	if err == nil {
		return raw, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}

	if data.Previous == nil {
		for _, group := range [][]requirement{result.Matched, result.Missing} {
			for _, skill := range group {
				if _, err := tx.ExecContext(ctx, "INSERT INTO skills (canonical_name) VALUES ($1) ON CONFLICT DO NOTHING", skill.Name); err != nil {
					return nil, false, err
				}
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO job_skills (user_id, job_id, skill_id, priority, evidence)
					SELECT $1, $2, id, $4, $5 FROM skills WHERE lower(btrim(canonical_name)) = lower(btrim($3))
					ON CONFLICT (user_id, job_id, skill_id)
					DO UPDATE SET priority = EXCLUDED.priority, evidence = EXCLUDED.evidence`,
					owner, id, skill.Name, skill.Priority, skill.Evidence); err != nil {
					return nil, false, err
				}
			}
		}
	}
	raw, err = json.Marshal(result)
	if err != nil {
		return nil, false, err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO job_matches (user_id, job_id, job_version, profile_revision, rules_version, score, explanation)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb)`, owner, id, version, revision, rulesVersion, result.Score, raw)
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return raw, true, nil
}

func (h *Handler) saveImportedJob(ctx context.Context, owner string, importID pgtype.UUID, j *job) error {
	row := h.db.QueryRowContext(ctx, `
		WITH preview AS (
			DELETE FROM job_imports WHERE user_id = $1 AND id = $2 RETURNING *
		)
		INSERT INTO jobs (user_id, title, description, company, source_url, source_observed_at, source_metadata)
		SELECT user_id, NULLIF($3, ''), $4, company, source_url, observed_at, metadata FROM preview
		RETURNING id, COALESCE(title, ''), description, source_url, COALESCE(company, ''), source_observed_at, source_metadata`,
		owner, importID, j.Title, j.Description)
	return scanJob(row, j)
}

func scanJob(row interface{ Scan(...any) error }, j *job) error {
	var sourceURL, company string
	var observedAt time.Time
	var metadata []byte
	if err := row.Scan(&j.ID, &j.Title, &j.Description, &sourceURL, &company, &observedAt, &metadata); err != nil {
		return err
	}
	if sourceURL == "" {
		return nil
	}
	source := jobSource{URL: sourceURL, Company: company, ObservedAt: observedAt}
	if metadata != nil {
		if err := json.Unmarshal(metadata, &source.postingMetadata); err != nil {
			return err
		}
	}
	j.Source = &source
	return nil
}
