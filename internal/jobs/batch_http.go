package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"careerpilot/internal/discovery"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxBatchItems = 8

type batchJobInput struct {
	JobID string `json:"jobId,omitempty"`
	URL   string `json:"url,omitempty"`
}

type batchTarget struct {
	id       string
	listing  discovery.Listing
	provider string
	observed time.Time
}

func (h *Handler) CreateBatch(catalog *discovery.Handler) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, r *http.Request, owner string) {
		var input struct {
			ResumeID string          `json:"resumeId"`
			Jobs     []batchJobInput `json:"jobs"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
		decoder.DisallowUnknownFields()
		var resumeID pgtype.UUID
		if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) ||
			resumeID.Scan(input.ResumeID) != nil || len(input.Jobs) < 1 || len(input.Jobs) > maxBatchItems {
			fail(w, http.StatusUnprocessableEntity, "invalid_batch", "Choose a resume and one to eight jobs.")
			return
		}
		targets := make([]batchTarget, 0, len(input.Jobs))
		for _, choice := range input.Jobs {
			if (choice.JobID == "") == (choice.URL == "") {
				fail(w, http.StatusUnprocessableEntity, "invalid_batch", "Each selection must identify one saved or discovered job.")
				return
			}
			if choice.JobID != "" {
				var id pgtype.UUID
				if id.Scan(choice.JobID) != nil {
					fail(w, http.StatusNotFound, "job_not_found", "A saved job could not be found.")
					return
				}
				targets = append(targets, batchTarget{id: choice.JobID})
			} else {
				listing, source, observed, ok := catalog.Find(choice.URL)
				if !ok {
					fail(w, http.StatusNotFound, "job_not_found", "Refresh discovery and select the jobs again.")
					return
				}
				targets = append(targets, batchTarget{listing: listing, provider: source, observed: observed})
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		id, err := h.enqueueBatch(ctx, owner, input.ResumeID, targets)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			fail(w, http.StatusNotFound, "job_or_resume_not_found", "A selected job or resume could not be found.")
		case errors.Is(err, errBatchPending):
			fail(w, http.StatusConflict, "batch_pending", "Finish the active batch before starting another.")
		case err != nil:
			unavailable(w, "queue resume batch", err)
		default:
			w.Header().Set("Location", "/api/v1/resume-batches/"+id)
			send(w, http.StatusAccepted, map[string]string{"id": id})
		}
	}
}

var errBatchPending = errors.New("active batch exists")

func (h *Handler) enqueueBatch(ctx context.Context, owner, resumeID string, targets []batchTarget) (string, error) {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", "resume-batch:"+owner); err != nil {
		return "", err
	}
	var active bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM resume_batch_items WHERE user_id = $1 AND state IN ('queued','running'))", owner).Scan(&active); err != nil {
		return "", err
	}
	if active {
		return "", errBatchPending
	}
	var batchID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO resume_batches (user_id,resume_id)
		SELECT user_id,id FROM resumes WHERE user_id = $1 AND id = $2 RETURNING id`, owner, resumeID).Scan(&batchID)
	if err != nil {
		return "", err
	}
	for _, target := range targets {
		var id string
		if target.id != "" {
			err = tx.QueryRowContext(ctx, "SELECT id FROM jobs WHERE user_id = $1 AND id = $2", owner, target.id).Scan(&id)
		} else {
			err = tx.QueryRowContext(ctx, "SELECT id FROM jobs WHERE user_id = $1 AND source_url = $2 ORDER BY created_at DESC LIMIT 1", owner, target.listing.URL).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				err = tx.QueryRowContext(ctx, `
					INSERT INTO jobs (user_id,title,description,company,source_url,source_observed_at,source_metadata)
					VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,jsonb_build_object('provider',$7::text,'location',$8::text)) RETURNING id`,
					owner, target.listing.Title, target.listing.Description, target.listing.Company, target.listing.URL, target.observed,
					target.provider, target.listing.Location).Scan(&id)
			}
		}
		if err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO resume_batch_items (user_id,batch_id,job_id) VALUES ($1,$2,$3)
			ON CONFLICT (user_id,batch_id,job_id) DO NOTHING`, owner, batchID, id); err != nil {
			return "", err
		}
	}
	return batchID, tx.Commit()
}

func (h *Handler) Batches(w http.ResponseWriter, r *http.Request, owner string) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var raw []byte
	err := h.db.QueryRowContext(ctx, `
		SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id,'createdAt',created_at) ORDER BY created_at DESC),'[]'::jsonb)
		FROM (SELECT id,created_at FROM resume_batches WHERE user_id=$1 ORDER BY created_at DESC LIMIT 10) b`, owner).Scan(&raw)
	if err != nil {
		unavailable(w, "list resume batches", err)
		return
	}
	send(w, http.StatusOK, json.RawMessage(raw))
}

func (h *Handler) Batch(w http.ResponseWriter, r *http.Request, owner string) {
	var id pgtype.UUID
	if id.Scan(r.PathValue("id")) != nil {
		fail(w, http.StatusNotFound, "batch_not_found", "Resume batch not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var raw []byte
	err := h.db.QueryRowContext(ctx, `
		SELECT jsonb_build_object('id', b.id, 'resumeId', b.resume_id, 'items', COALESCE((
			SELECT jsonb_agg(jsonb_build_object(
				'id', i.id, 'jobId', j.id, 'title', COALESCE(NULLIF(j.title,''),left(j.description,72)),
				'company', j.company, 'state', i.state, 'attempts', i.attempts, 'message', i.message,
				'versionId', i.version_id
			) ORDER BY i.id)
			FROM resume_batch_items i JOIN jobs j ON j.user_id=i.user_id AND j.id=i.job_id
			WHERE i.user_id=b.user_id AND i.batch_id=b.id
		), '[]'::jsonb)) FROM resume_batches b WHERE b.user_id=$1 AND b.id=$2`, owner, id).Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "batch_not_found", "Resume batch not found.")
	case err != nil:
		unavailable(w, "read resume batch", err)
	default:
		send(w, http.StatusOK, json.RawMessage(raw))
	}
}
