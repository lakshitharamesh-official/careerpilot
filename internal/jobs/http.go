package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"careerpilot/internal/platform/gemini"
	"careerpilot/internal/platform/greenhouse"
	"github.com/jackc/pgx/v5/pgtype"
)

type generator interface {
	Generate(context.Context, string, string, json.RawMessage) (string, error)
	Model() string
}

type Handler struct {
	batchPause atomic.Int64
	db         *sql.DB
	greenhouse *greenhouse.Client
	imports    chan struct{}
	model      generator
	inFlight   chan struct{}
	mu         sync.Mutex
	retryAt    map[string]time.Time
}

func New(db *sql.DB, model generator) *Handler {
	return &Handler{
		db: db, model: model, inFlight: make(chan struct{}, 4), retryAt: make(map[string]time.Time),
		greenhouse: greenhouse.New(), imports: make(chan struct{}, 4),
	}
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request, owner string) {
	var j job
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 100<<10))
	decoder.DisallowUnknownFields()
	var input struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		ImportID    string `json:"importId"`
		LinkedInURL string `json:"linkedinUrl"`
		Company     string `json:"company"`
		Location    string `json:"location"`
	}
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		fail(w, http.StatusBadRequest, "invalid_job", "Send one job description and an optional title.")
		return
	}
	j.Title, j.Description = strings.TrimSpace(input.Title), strings.TrimSpace(input.Description)
	if j.Description == "" || utf8.RuneCountInString(j.Description) > maxDescription ||
		utf8.RuneCountInString(j.Title) > 160 || strings.ContainsRune(j.Title+j.Description, 0) {
		fail(w, http.StatusUnprocessableEntity, "invalid_job", "Enter a description up to 16,000 characters and a title up to 160 characters.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var err error
	if input.ImportID == "" {
		if input.LinkedInURL == "" {
			err = h.db.QueryRowContext(ctx, `
				INSERT INTO jobs (user_id, title, description) VALUES ($1, NULLIF($2, ''), $3) RETURNING id`,
				owner, j.Title, j.Description).Scan(&j.ID)
		} else {
			source, parseErr := url.Parse(strings.TrimSpace(input.LinkedInURL))
			if parseErr != nil || source.Scheme != "https" || source.User != nil ||
				(source.Host != "www.linkedin.com" && source.Host != "linkedin.com") ||
				!strings.HasPrefix(source.Path, "/jobs/view/") || strings.Trim(source.Path[len("/jobs/view/"):], "/") == "" ||
				len(source.Path) > 1024 || len(input.Company) > 240 || len(input.Location) > 240 ||
				strings.ContainsRune(input.Company+input.Location, 0) {
				fail(w, http.StatusUnprocessableEntity, "invalid_linkedin_job", "Enter a LinkedIn job posting URL and paste its description.")
				return
			}
			source.RawQuery, source.Fragment, source.ForceQuery = "", "", false
			row := h.db.QueryRowContext(ctx, `
				INSERT INTO jobs (user_id,title,description,company,source_url,source_metadata)
				VALUES ($1,NULLIF($2,''),$3,NULLIF($4,''),$5,jsonb_build_object('provider','LinkedIn (manual)','location',$6::text))
				RETURNING id,COALESCE(title,''),description,source_url,COALESCE(company,''),source_observed_at,source_metadata`,
				owner, j.Title, j.Description, strings.TrimSpace(input.Company), source.String(), strings.TrimSpace(input.Location))
			err = scanJob(row, &j)
		}
	} else {
		var importID pgtype.UUID
		if importID.Scan(input.ImportID) != nil {
			fail(w, http.StatusUnprocessableEntity, "invalid_import", "Import the job again before saving.")
			return
		}
		err = h.saveImportedJob(ctx, owner, importID, &j)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, http.StatusConflict, "import_changed", "This preview is no longer current. Import the job again before saving.")
			return
		}
	}
	if err != nil {
		unavailable(w, "save job", err)
		return
	}
	send(w, http.StatusCreated, j)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request, owner string) {
	var id pgtype.UUID
	if id.Scan(r.PathValue("id")) != nil {
		fail(w, http.StatusNotFound, "job_not_found", "Saved job not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var j job
	err := scanJob(h.db.QueryRowContext(ctx, `
		SELECT id, COALESCE(title,''),description,COALESCE(source_url,''),COALESCE(company,''),source_observed_at,source_metadata
		FROM jobs WHERE user_id=$1 AND id=$2`, owner, id), &j)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "job_not_found", "Saved job not found.")
	case err != nil:
		unavailable(w, "load job", err)
	default:
		send(w, http.StatusOK, j)
	}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request, owner string) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	rows, err := h.db.QueryContext(ctx, `
		SELECT id, COALESCE(title, ''), description, COALESCE(source_url, ''),
			COALESCE(company, ''), source_observed_at, source_metadata FROM jobs
		WHERE user_id = $1 ORDER BY created_at DESC, id DESC LIMIT 20`, owner)
	if err != nil {
		unavailable(w, "list jobs", err)
		return
	}
	defer rows.Close()
	jobs := []job{}
	for rows.Next() {
		var j job
		if err := scanJob(rows, &j); err != nil {
			unavailable(w, "list jobs", err)
			return
		}
		jobs = append(jobs, j)
	}
	if err := rows.Err(); err != nil {
		unavailable(w, "list jobs", err)
		return
	}
	send(w, http.StatusOK, map[string][]job{"items": jobs})
}

func (h *Handler) Match(w http.ResponseWriter, r *http.Request, owner string) {
	id := r.PathValue("id")
	data, ok := h.loadMatchInputs(w, r, owner, id)
	if !ok {
		return
	}
	var requirements []requirement
	var model string
	if data.Previous != nil {
		var previous matchResult
		if err := json.Unmarshal(data.Previous, &previous); err != nil {
			unavailable(w, "load prior match", err)
			return
		}
		if previous.ProfileRevision == data.Revision {
			send(w, http.StatusOK, json.RawMessage(data.Previous))
			return
		}
		requirements = append(previous.Matched, previous.Missing...)
		model = previous.Model
	} else {
		select {
		case h.inFlight <- struct{}{}:
			defer func() { <-h.inFlight }()
		default:
			fail(w, http.StatusTooManyRequests, "match_busy", "Job analysis is busy. Try again shortly.")
			return
		}
		if !h.reserve(owner, time.Now()) {
			fail(w, http.StatusTooManyRequests, "match_rate_limited", "Wait a minute before analyzing another job.")
			return
		}
		raw, err := h.model.Generate(r.Context(), instruction, data.Description, requirementSchema)
		switch {
		case errors.Is(err, gemini.ErrNotConfigured):
			fail(w, http.StatusServiceUnavailable, "gemini_not_configured", "Set GEMINI_API_KEY on the Go server to analyze this job.")
			return
		case errors.Is(err, gemini.ErrTimeout):
			fail(w, http.StatusGatewayTimeout, "gemini_timeout", "Gemini did not respond in time. Your job is saved. Retry or enter the required and preferred skills yourself.")
			return
		case err != nil:
			fail(w, http.StatusServiceUnavailable, "gemini_unavailable", "Gemini could not analyze this posting. Your job is saved. Retry or enter the skills yourself.")
			return
		}
		requirements, err = validateRequirements(raw, data.Description)
		if err != nil {
			fail(w, http.StatusBadGateway, "invalid_requirements", "Gemini did not return verifiable requirements for this description.")
			return
		}
		model = h.model.Model()
	}
	h.persistMatch(w, r, owner, id, data, score(requirements, data.Skills, data.Revision, model))
}

func (h *Handler) loadMatchInputs(w http.ResponseWriter, r *http.Request, owner, id string) (snapshot, bool) {
	var uuid pgtype.UUID
	if uuid.Scan(id) != nil {
		fail(w, http.StatusNotFound, "job_not_found", "Job not found.")
		return snapshot{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	data, err := h.snapshot(ctx, owner, id)
	cancel()
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "job_not_found", "Job not found.")
		return snapshot{}, false
	}
	if err != nil {
		unavailable(w, "load match inputs", err)
		return snapshot{}, false
	}
	if len(data.Skills) == 0 {
		fail(w, http.StatusUnprocessableEntity, "no_confirmed_skills", "Confirm at least one skill in your candidate profile before matching a job.")
		return snapshot{}, false
	}
	return data, true
}

func (h *Handler) persistMatch(w http.ResponseWriter, r *http.Request, owner, id string, data snapshot, result matchResult) {
	saveCtx, saveCancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer saveCancel()
	raw, created, err := h.saveMatch(saveCtx, owner, id, data, result)
	switch {
	case errors.Is(err, errStale):
		fail(w, http.StatusConflict, "match_stale", "Your profile or job changed during matching. Try again.")
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "job_not_found", "Job not found.")
	case err != nil:
		unavailable(w, "save job match", err)
	case created:
		send(w, http.StatusCreated, raw)
	default:
		send(w, http.StatusOK, raw)
	}
}

func (h *Handler) reserve(owner string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for user, until := range h.retryAt {
		if !until.After(now) {
			delete(h.retryAt, user)
		}
	}
	if h.retryAt[owner].After(now) || len(h.retryAt) >= 4096 {
		return false
	}
	h.retryAt[owner] = now.Add(time.Minute)
	return true
}

func unavailable(w http.ResponseWriter, operation string, err error) {
	slog.Error("job database operation failed", "operation", operation, "error_type", fmt.Sprintf("%T", err))
	fail(w, http.StatusServiceUnavailable, "jobs_unavailable", "Job storage is temporarily unavailable.")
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
