package tracker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

type Handler struct {
	db *sql.DB
}

func New(db *sql.DB) *Handler {
	return &Handler{db: db}
}

type application struct {
	JobID     string    `json:"jobId"`
	Status    string    `json:"status"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request, owner string) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	var data []byte
	err := h.db.QueryRowContext(ctx, `
		WITH owned_jobs AS (
			SELECT j.id AS job_id,
			       COALESCE(NULLIF(j.title, ''), left(j.description, 72)) AS title,
			       COALESCE(j.company, '') AS company,
			       j.created_at,
			       j.source_url,
			       a.status, a.updated_at, a.notes, a.next_action_on,
			       rv.id AS resume_version_id, rv.resume_id, rv.created_at AS resume_version_created_at
			FROM jobs j
			LEFT JOIN applications a ON a.user_id = j.user_id AND a.job_id = j.id
			LEFT JOIN resume_versions rv ON rv.user_id = a.user_id AND rv.id = a.resume_version_id
			WHERE j.user_id = $1
		)
		SELECT jsonb_build_object(
			'items', COALESCE(jsonb_agg(jsonb_build_object(
				'jobId', job_id, 'title', title, 'company', company,
				'status', status, 'updatedAt', updated_at, 'notes', notes,
				'nextActionOn', COALESCE(next_action_on::text, ''), 'sourceUrl', source_url,
				'resumeVersion', CASE WHEN resume_version_id IS NOT NULL THEN jsonb_build_object(
					'id', resume_version_id, 'resumeId', resume_id, 'createdAt', resume_version_created_at
				) END
			) ORDER BY updated_at DESC, job_id) FILTER (WHERE status IS NOT NULL), '[]'::jsonb),
			'availableJobs', COALESCE(jsonb_agg(jsonb_build_object(
				'jobId', job_id, 'title', title, 'company', company, 'sourceUrl', source_url
			) ORDER BY created_at DESC, job_id) FILTER (WHERE status IS NULL), '[]'::jsonb)
		) FROM owned_jobs`, owner).Scan(&data)
	if err != nil {
		unavailable(w, "list", err)
		return
	}
	send(w, http.StatusOK, json.RawMessage(data))
}

// Add is idempotent. Adding an existing application preserves its current stage.
func (h *Handler) Add(w http.ResponseWriter, r *http.Request, owner string) {
	var jobID pgtype.UUID
	if jobID.Scan(r.PathValue("jobId")) != nil {
		fail(w, http.StatusNotFound, "job_not_found", "Saved job not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	var item application
	err := h.db.QueryRowContext(ctx, `
		INSERT INTO applications (user_id, job_id)
		SELECT user_id, id FROM jobs WHERE user_id = $1 AND id = $2
		ON CONFLICT (user_id, job_id) DO UPDATE SET job_id = EXCLUDED.job_id
		RETURNING job_id, status, updated_at`, owner, jobID).
		Scan(&item.JobID, &item.Status, &item.UpdatedAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "job_not_found", "Saved job not found.")
	case err != nil:
		unavailable(w, "add", err)
	default:
		send(w, http.StatusOK, item)
	}
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request, owner string) {
	var jobID pgtype.UUID
	if jobID.Scan(r.PathValue("jobId")) != nil {
		fail(w, http.StatusNotFound, "application_not_found", "Application not found.")
		return
	}

	var input struct {
		Status string `json:"status"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		fail(w, http.StatusBadRequest, "invalid_status", "Send one application stage.")
		return
	}
	switch input.Status {
	case "saved", "applied", "interviewing", "offer", "rejected":
	default:
		fail(w, http.StatusUnprocessableEntity, "invalid_status", "Choose a valid application stage.")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var item application
	err := h.db.QueryRowContext(ctx, `
		UPDATE applications
		SET status = $3, updated_at = CASE WHEN status = $3 THEN updated_at ELSE now() END
		WHERE user_id = $1 AND job_id = $2
		RETURNING job_id, status, updated_at`, owner, jobID, input.Status).
		Scan(&item.JobID, &item.Status, &item.UpdatedAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "application_not_found", "Application not found.")
	case err != nil:
		unavailable(w, "update", err)
	default:
		send(w, http.StatusOK, item)
	}
}

func unavailable(w http.ResponseWriter, operation string, err error) {
	slog.Error("tracker database operation failed", "operation", operation, "error_type", fmt.Sprintf("%T", err))
	fail(w, http.StatusServiceUnavailable, "tracker_unavailable", "Application Tracker is temporarily unavailable.")
}

func fail(w http.ResponseWriter, status int, code, message string) {
	send(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func send(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
