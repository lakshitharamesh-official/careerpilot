package tracker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"
)

func (h *Handler) AttachResume(w http.ResponseWriter, r *http.Request, owner string) {
	var jobID, versionID pgtype.UUID
	if jobID.Scan(r.PathValue("jobId")) != nil || versionID.Scan(r.PathValue("versionId")) != nil {
		fail(w, http.StatusNotFound, "resume_version_not_found", "Resume version for this job not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var item application
	err := h.db.QueryRowContext(ctx, `
		INSERT INTO applications (user_id, job_id, resume_version_id)
		SELECT user_id, job_id, id FROM resume_versions WHERE user_id = $1 AND job_id = $2 AND id = $3
		ON CONFLICT (user_id, job_id) DO UPDATE SET
			resume_version_id = EXCLUDED.resume_version_id,
			updated_at = CASE WHEN applications.resume_version_id IS DISTINCT FROM EXCLUDED.resume_version_id
			                  THEN now() ELSE applications.updated_at END
		RETURNING job_id, status, updated_at`, owner, jobID, versionID).
		Scan(&item.JobID, &item.Status, &item.UpdatedAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "resume_version_not_found", "Resume version for this job not found.")
	case err != nil:
		unavailable(w, "attach resume", err)
	default:
		send(w, http.StatusOK, item)
	}
}

func (h *Handler) SaveDetails(w http.ResponseWriter, r *http.Request, owner string) {
	var jobID pgtype.UUID
	if jobID.Scan(r.PathValue("jobId")) != nil {
		fail(w, http.StatusNotFound, "application_not_found", "Application not found.")
		return
	}
	var input struct {
		Notes        *string `json:"notes"`
		NextActionOn string  `json:"nextActionOn"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) ||
		input.Notes == nil || utf8.RuneCountInString(*input.Notes) > 4000 || strings.ContainsRune(*input.Notes, 0) {
		fail(w, http.StatusUnprocessableEntity, "invalid_application_details", "Enter notes of up to 4,000 characters and an optional date.")
		return
	}
	if input.NextActionOn != "" {
		date, err := time.Parse("2006-01-02", input.NextActionOn)
		if err != nil || date.Year() == 0 {
			fail(w, http.StatusUnprocessableEntity, "invalid_next_action", "Choose a valid date for the next action.")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var updatedAt time.Time
	err := h.db.QueryRowContext(ctx, `
		UPDATE applications SET notes = $3, next_action_on = NULLIF($4, '')::date, updated_at = now()
		WHERE user_id = $1 AND job_id = $2 RETURNING updated_at`, owner, jobID, *input.Notes, input.NextActionOn).
		Scan(&updatedAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "application_not_found", "Application not found.")
	case err != nil:
		unavailable(w, "save application details", err)
	default:
		send(w, http.StatusOK, map[string]any{"notes": *input.Notes, "nextActionOn": input.NextActionOn, "updatedAt": updatedAt})
	}
}
