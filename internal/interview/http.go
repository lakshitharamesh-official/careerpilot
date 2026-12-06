package interview

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"
)

type Handler struct{ db *sql.DB }

func New(db *sql.DB) *Handler { return &Handler{db: db} }

func (h *Handler) List(w http.ResponseWriter, r *http.Request, owner string) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var data []byte
	err := h.db.QueryRowContext(ctx, `
		SELECT COALESCE(jsonb_agg(jsonb_build_object(
			'id', id, 'jobTitle', job_title, 'createdAt', created_at
		) ORDER BY created_at DESC, id DESC), '[]'::jsonb)
		FROM resume_versions
		WHERE user_id = $1 AND jsonb_array_length(report->'questions') > 0`, owner).Scan(&data)
	if err != nil {
		unavailable(w, err)
		return
	}
	send(w, http.StatusOK, json.RawMessage(data))
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request, owner string) {
	var id pgtype.UUID
	if id.Scan(r.PathValue("id")) != nil {
		fail(w, http.StatusNotFound, "interview_not_found", "Interview practice not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var data []byte
	err := h.db.QueryRowContext(ctx, `
		SELECT jsonb_build_object(
			'jobTitle', v.job_title, 'questions', COALESCE(v.report->'questions', '[]'::jsonb),
			'answers', COALESCE((SELECT jsonb_object_agg(a.question_index::text, a.answer)
				FROM interview_answers a WHERE a.user_id = v.user_id AND a.resume_version_id = v.id), '{}'::jsonb)
		)
		FROM resume_versions v WHERE v.user_id = $1 AND v.id = $2`, owner, id).Scan(&data)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "interview_not_found", "Interview practice not found.")
	case err != nil:
		unavailable(w, err)
	default:
		send(w, http.StatusOK, json.RawMessage(data))
	}
}

func (h *Handler) SaveAnswer(w http.ResponseWriter, r *http.Request, owner string) {
	var id pgtype.UUID
	index, err := strconv.Atoi(r.PathValue("index"))
	if id.Scan(r.PathValue("id")) != nil || err != nil || index < 0 || index > 2 {
		fail(w, http.StatusNotFound, "question_not_found", "Practice question not found.")
		return
	}
	var input struct {
		Answer string `json:"answer"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		fail(w, http.StatusBadRequest, "invalid_answer", "Send one practice answer.")
		return
	}
	answer := strings.TrimSpace(input.Answer)
	if answer == "" || utf8.RuneCountInString(answer) > 4000 || strings.ContainsRune(answer, 0) {
		fail(w, http.StatusUnprocessableEntity, "invalid_answer", "Enter an answer up to 4,000 characters.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	err = h.db.QueryRowContext(ctx, `
		INSERT INTO interview_answers (user_id, resume_version_id, question_index, answer)
		SELECT v.user_id, v.id, $3::smallint, $4 FROM resume_versions v
		WHERE v.user_id = $1 AND v.id = $2 AND v.report->'questions'->($3::integer) IS NOT NULL
		ON CONFLICT (user_id, resume_version_id, question_index) DO UPDATE
		SET answer = EXCLUDED.answer, updated_at = now()
		RETURNING answer`, owner, id, index, answer).Scan(&answer)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "question_not_found", "Practice question not found.")
	case err != nil:
		unavailable(w, err)
	default:
		send(w, http.StatusOK, map[string]string{"answer": answer})
	}
}

func unavailable(w http.ResponseWriter, err error) {
	slog.Warn("interview practice database operation failed", "error_type", fmt.Sprintf("%T", err))
	fail(w, http.StatusServiceUnavailable, "interview_unavailable", "Interview practice is temporarily unavailable.")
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
