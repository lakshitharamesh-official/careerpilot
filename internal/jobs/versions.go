package jobs

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

type versionSummary struct {
	ID        string    `json:"id"`
	JobID     string    `json:"jobId"`
	JobTitle  string    `json:"jobTitle"`
	CreatedAt time.Time `json:"createdAt"`
}

type resumeVersion struct {
	versionSummary
	SourceURL string          `json:"sourceUrl,omitempty"`
	Text      string          `json:"text"`
	Report    json.RawMessage `json:"report"`
}

func (h *Handler) SaveVersion(w http.ResponseWriter, r *http.Request, owner string) {
	input, ok := readDraft(w, r)
	if !ok {
		return
	}
	if input.Text == nil {
		fail(w, http.StatusUnprocessableEntity, "invalid_draft", "Review the draft before saving a version.")
		return
	}
	target, ok := h.resumeJobForRequest(w, r, owner, input.JobID)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	version, err := storeVersion(ctx, h.db, owner, r.PathValue("id"), input.JobID, target, *input.Text)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusConflict, "draft_changed", "The resume or job changed. Reopen the draft and try again.")
	case err != nil:
		unavailable(w, "save tailored resume", err)
	default:
		version.SourceURL = target.SourceURL
		send(w, http.StatusOK, version)
	}
}

type versionStore interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func storeVersion(ctx context.Context, db versionStore, owner, resumeID, jobID string, target resumeJob, text string) (resumeVersion, error) {
	report, err := json.Marshal(reportDraft(text, target))
	if err != nil {
		return resumeVersion{}, err
	}
	hash := sha256.Sum256([]byte(text))
	var version resumeVersion
	err = db.QueryRowContext(ctx, `
		INSERT INTO resume_versions (user_id, resume_id, job_id, job_version, job_title, content, content_hash, report)
		SELECT r.user_id, r.id, j.id, j.version, $5, $6, $7, $8::jsonb
		FROM resumes r JOIN jobs j ON j.user_id = r.user_id
		WHERE r.user_id = $1 AND r.id = $2 AND j.id = $3 AND j.version = $4
		ON CONFLICT (user_id, resume_id, job_id, job_version, content_hash)
		DO UPDATE SET content_hash = EXCLUDED.content_hash
		RETURNING id, job_id, job_title, created_at, content, report`,
		owner, resumeID, jobID, target.JobVersion, target.JobTitle, text, hash[:], report).
		Scan(&version.ID, &version.JobID, &version.JobTitle, &version.CreatedAt, &version.Text, &version.Report)
	version.SourceURL = target.SourceURL
	return version, err
}

func (h *Handler) ListVersions(w http.ResponseWriter, r *http.Request, owner string) {
	var resumeID pgtype.UUID
	if resumeID.Scan(r.PathValue("id")) != nil {
		fail(w, http.StatusNotFound, "resume_not_found", "Resume not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	rows, err := h.db.QueryContext(ctx, `
		SELECT id, job_id, job_title, created_at FROM resume_versions
		WHERE user_id = $1 AND resume_id = $2 ORDER BY created_at DESC, id DESC LIMIT 20`, owner, resumeID)
	if err != nil {
		unavailable(w, "list tailored resumes", err)
		return
	}
	defer rows.Close()
	items := []versionSummary{}
	for rows.Next() {
		var version versionSummary
		if err := rows.Scan(&version.ID, &version.JobID, &version.JobTitle, &version.CreatedAt); err != nil {
			unavailable(w, "list tailored resumes", err)
			return
		}
		items = append(items, version)
	}
	if err := rows.Err(); err != nil {
		unavailable(w, "list tailored resumes", err)
		return
	}
	send(w, http.StatusOK, map[string][]versionSummary{"items": items})
}

func (h *Handler) GetVersion(w http.ResponseWriter, r *http.Request, owner string) {
	var resumeID, versionID pgtype.UUID
	if resumeID.Scan(r.PathValue("id")) != nil || versionID.Scan(r.PathValue("versionId")) != nil {
		fail(w, http.StatusNotFound, "resume_version_not_found", "Resume version not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var version resumeVersion
	err := h.db.QueryRowContext(ctx, `
		SELECT rv.id, rv.job_id, rv.job_title, rv.created_at, rv.content, rv.report, COALESCE(j.source_url, '')
		FROM resume_versions rv JOIN jobs j ON rv.user_id = j.user_id AND rv.job_id = j.id
		WHERE rv.user_id = $1 AND rv.resume_id = $2 AND rv.id = $3`, owner, resumeID, versionID).
		Scan(&version.ID, &version.JobID, &version.JobTitle, &version.CreatedAt, &version.Text, &version.Report, &version.SourceURL)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "resume_version_not_found", "Resume version not found.")
	case err != nil:
		unavailable(w, "load tailored resume", err)
	default:
		send(w, http.StatusOK, version)
	}
}
