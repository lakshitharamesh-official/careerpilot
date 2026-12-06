package profile

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

var (
	errReviewConflict   = errors.New("draft has already been reviewed or changed")
	errInvalidSelection = errors.New("invalid selection")
)

func (h *Handler) review(ctx context.Context, owner, lookupID, draftID string, selected []int, linkedin bool) (int64, error) {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	// Serialize profile mutations so simultaneous imports can safely deduplicate.
	var revision int64
	err = tx.QueryRowContext(ctx, "SELECT revision FROM candidate_profiles WHERE user_id = $1 FOR UPDATE", owner).Scan(&revision)
	if err != nil {
		return 0, err
	}
	var sourceID string
	var raw []byte
	query := `
		SELECT s.id, s.draft FROM resumes r
		JOIN profile_sources s ON s.user_id = r.user_id AND s.id = r.source_id
		WHERE r.user_id = $1 AND r.id = $2 FOR UPDATE OF s`
	if linkedin {
		query = "SELECT id, draft FROM profile_sources WHERE user_id = $1 AND id = $2 AND kind = 'linkedin' FOR UPDATE"
	}
	err = tx.QueryRowContext(ctx, query, owner, lookupID).Scan(&sourceID, &raw)
	if err != nil {
		return 0, err
	}
	var d draft
	if raw == nil {
		return 0, errReviewConflict
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return 0, err
	}
	if d.ID != draftID || d.Reviewed {
		return 0, errReviewConflict
	}
	for _, index := range selected {
		if index < 0 || index >= len(d.Facts) {
			return 0, errInvalidSelection
		}
		if err := insertFact(ctx, tx, owner, sourceID, d.Facts[index]); err != nil {
			return 0, err
		}
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE profile_sources SET draft = jsonb_set(draft, '{reviewed}', 'true'::jsonb)
		WHERE user_id = $1 AND id = $2`, owner, sourceID)
	if err != nil {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `
		UPDATE candidate_profiles SET revision = revision + 1, updated_at = now()
		WHERE user_id = $1 RETURNING revision`, owner).Scan(&revision)
	if err != nil {
		return 0, err
	}
	return revision, tx.Commit()
}

func insertFact(ctx context.Context, tx *sql.Tx, owner, sourceID string, f fact) error {
	switch f.Kind {
	case "skill":
		if _, err := tx.ExecContext(ctx, "INSERT INTO skills (canonical_name) VALUES ($1) ON CONFLICT DO NOTHING", f.Name); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO candidate_skills (user_id, source_id, skill_id, evidence)
			SELECT $1, $2, id, $4 FROM skills WHERE lower(btrim(canonical_name)) = lower(btrim($3))
			ON CONFLICT DO NOTHING`, owner, sourceID, f.Name, f.Evidence)
		return err
	case "experience":
		_, err := tx.ExecContext(ctx, `
			INSERT INTO experiences (user_id, source_id, title, employer, evidence)
			SELECT $1, $2, $3, NULLIF($4, ''), $5
			WHERE NOT EXISTS (SELECT FROM experiences WHERE user_id = $1
				AND lower(title) = lower($3) AND lower(COALESCE(employer, '')) = lower($4))`,
			owner, sourceID, f.Name, f.Detail, f.Evidence)
		return err
	case "education":
		_, err := tx.ExecContext(ctx, `
			INSERT INTO education (user_id, source_id, institution, credential, evidence)
			SELECT $1, $2, $3, NULLIF($4, ''), $5
			WHERE NOT EXISTS (SELECT FROM education WHERE user_id = $1
				AND lower(institution) = lower($3) AND lower(COALESCE(credential, '')) = lower($4))`,
			owner, sourceID, f.Name, f.Detail, f.Evidence)
		return err
	case "project":
		_, err := tx.ExecContext(ctx, `
			INSERT INTO projects (user_id, source_id, name, description, evidence)
			SELECT $1, $2, $3, NULLIF($4, ''), $5
			WHERE NOT EXISTS (SELECT FROM projects WHERE user_id = $1 AND lower(name) = lower($3))`,
			owner, sourceID, f.Name, f.Detail, f.Evidence)
		return err
	default:
		return errors.New("unexpected stored fact kind")
	}
}
