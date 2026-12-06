package profile

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"careerpilot/internal/platform/gemini"
	"github.com/jackc/pgx/v5/pgtype"
)

type generator interface {
	Generate(context.Context, string, string, json.RawMessage) (string, error)
	Model() string
}

type Handler struct {
	db       *sql.DB
	model    generator
	inFlight chan struct{}
	mu       sync.Mutex
	retryAt  map[string]time.Time
}

func New(db *sql.DB, model generator) *Handler {
	return &Handler{db: db, model: model, inFlight: make(chan struct{}, 4), retryAt: make(map[string]time.Time)}
}

func (h *Handler) Draft(w http.ResponseWriter, r *http.Request, owner string) {
	h.getDraft(w, r, owner, false)
}

func (h *Handler) Extract(w http.ResponseWriter, r *http.Request, owner string) {
	h.getDraft(w, r, owner, true)
}

func (h *Handler) getDraft(w http.ResponseWriter, r *http.Request, owner string, extract bool) {
	var id pgtype.UUID
	if id.Scan(r.PathValue("id")) != nil {
		fail(w, http.StatusNotFound, "resume_not_found", "Resume not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	var sourceID, text string
	var stored []byte
	err := h.db.QueryRowContext(ctx, `
		SELECT s.id, r.extracted_text, s.draft FROM resumes r
		JOIN profile_sources s ON s.user_id = r.user_id AND s.id = r.source_id
		WHERE r.user_id = $1 AND r.id = $2`, owner, id).Scan(&sourceID, &text, &stored)
	cancel()
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "resume_not_found", "Resume not found.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	if stored != nil {
		send(w, http.StatusOK, json.RawMessage(stored))
		return
	}
	if !extract {
		send(w, http.StatusOK, nil)
		return
	}
	if len(text) > maxResumeText {
		fail(w, http.StatusUnprocessableEntity, "resume_text_too_long", "Upload a shorter resume to extract profile facts.")
		return
	}
	select {
	case h.inFlight <- struct{}{}:
		defer func() { <-h.inFlight }()
	default:
		fail(w, http.StatusTooManyRequests, "extraction_busy", "Extraction is busy. Try again in a moment.")
		return
	}
	if !h.reserve(owner, time.Now()) {
		fail(w, http.StatusTooManyRequests, "extraction_rate_limited", "Wait a minute before requesting another extraction.")
		return
	}

	result, err := h.model.Generate(r.Context(), instruction, text, factSchema)
	if errors.Is(err, gemini.ErrNotConfigured) {
		fail(w, http.StatusServiceUnavailable, "gemini_not_configured", "Set GEMINI_API_KEY on the Go server to extract profile facts.")
		return
	}
	if errors.Is(err, gemini.ErrTimeout) {
		fail(w, http.StatusGatewayTimeout, "gemini_timeout", "Gemini took too long to respond. Try the extraction again.")
		return
	}
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "gemini_unavailable", "Gemini could not finish the extraction. Try again in a minute.")
		return
	}
	facts, err := validateFacts(result, text)
	if err != nil {
		fail(w, http.StatusBadGateway, "invalid_extraction", "Gemini returned an unreadable draft. Try again in a minute.")
		return
	}
	// Empty results can be retried without saving an unreviewable draft.
	if len(facts) == 0 {
		fail(w, http.StatusUnprocessableEntity, "no_supported_facts", "No facts could be verified against the resume text.")
		return
	}
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		unavailable(w)
		return
	}
	stored, err = json.Marshal(draft{ID: hex.EncodeToString(token), Model: h.model.Model(), PromptVersion: promptVersion, Facts: facts})
	if err != nil {
		unavailable(w)
		return
	}

	saveCtx, saveCancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer saveCancel()
	// Keep the first draft if another server already saved one.
	err = h.db.QueryRowContext(saveCtx, `
		UPDATE profile_sources SET draft = COALESCE(draft, $3::jsonb)
		WHERE user_id = $1 AND id = $2 RETURNING draft`, owner, sourceID, stored).Scan(&stored)
	if err != nil {
		unavailable(w)
		return
	}
	send(w, http.StatusOK, json.RawMessage(stored))
}

func (h *Handler) reserve(owner string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, until := range h.retryAt {
		if !until.After(now) {
			delete(h.retryAt, id)
		}
	}
	if h.retryAt[owner].After(now) || len(h.retryAt) >= 4096 {
		return false
	}
	h.retryAt[owner] = now.Add(time.Minute)
	return true
}

func (h *Handler) Confirm(w http.ResponseWriter, r *http.Request, owner string) {
	h.confirm(w, r, owner, false)
}

func (h *Handler) ConfirmLinkedIn(w http.ResponseWriter, r *http.Request, owner string) {
	h.confirm(w, r, owner, true)
}

func (h *Handler) confirm(w http.ResponseWriter, r *http.Request, owner string, linkedin bool) {
	var id pgtype.UUID
	resumeID := r.PathValue("id")
	if id.Scan(resumeID) != nil {
		fail(w, http.StatusNotFound, "resume_not_found", "Resume not found.")
		return
	}
	var input struct {
		DraftID  string `json:"draftId"`
		Selected []*int `json:"selected"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) ||
		len(input.DraftID) != 32 || len(input.Selected) == 0 || len(input.Selected) > maxFacts {
		fail(w, http.StatusUnprocessableEntity, "invalid_selection", "Select at least one fact from the current draft.")
		return
	}
	indices := make([]int, 0, len(input.Selected))
	seen := make(map[int]bool)
	for _, position := range input.Selected {
		if position == nil || *position < 0 || *position >= maxFacts || seen[*position] {
			fail(w, http.StatusUnprocessableEntity, "invalid_selection", "Select facts from the current draft.")
			return
		}
		seen[*position] = true
		indices = append(indices, *position)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	revision, err := h.review(ctx, owner, resumeID, input.DraftID, indices, linkedin)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "source_not_found", "Profile source not found.")
	case errors.Is(err, errReviewConflict):
		fail(w, http.StatusConflict, "draft_conflict", "This draft has already been reviewed or changed. Reopen its source.")
	case errors.Is(err, errInvalidSelection):
		fail(w, http.StatusUnprocessableEntity, "invalid_selection", "Select facts from the current draft.")
	case err != nil:
		unavailable(w)
	default:
		send(w, http.StatusOK, map[string]int64{"revision": revision})
	}
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request, owner string) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var result []byte
	err := h.db.QueryRowContext(ctx, `
		WITH facts AS (
			SELECT 'skill' AS kind, s.canonical_name AS name, '' AS detail, cs.evidence, cs.source_id
			FROM candidate_skills cs JOIN skills s ON s.id = cs.skill_id WHERE cs.user_id = $1
			UNION ALL
			SELECT 'experience', title, COALESCE(employer, ''), evidence, source_id FROM experiences WHERE user_id = $1
			UNION ALL
			SELECT 'education', institution, COALESCE(credential, ''), evidence, source_id FROM education WHERE user_id = $1
			UNION ALL
			SELECT 'project', name, COALESCE(description, ''), evidence, source_id FROM projects WHERE user_id = $1
		)
		SELECT jsonb_build_object('revision', revision, 'facts', COALESCE((
			SELECT jsonb_agg(jsonb_build_object(
				'kind', kind, 'name', name, 'detail', detail, 'evidence', evidence, 'sourceId', source_id
			) ORDER BY kind, lower(name), detail, source_id) FROM facts
		), '[]'::jsonb))
		FROM candidate_profiles WHERE user_id = $1`, owner).Scan(&result)
	if err != nil {
		unavailable(w)
		return
	}
	send(w, http.StatusOK, json.RawMessage(result))
}

func send(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func fail(w http.ResponseWriter, status int, code, message string) {
	send(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func unavailable(w http.ResponseWriter) {
	fail(w, http.StatusServiceUnavailable, "profile_unavailable", "Profile storage is temporarily unavailable.")
}
