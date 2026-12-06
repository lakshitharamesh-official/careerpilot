package resume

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
	db      *sql.DB
	parsers chan struct{}
}

func New(db *sql.DB) *Handler {
	return &Handler{db: db, parsers: make(chan struct{}, 4)}
}

type document struct {
	ID        string    `json:"id"`
	SourceID  string    `json:"sourceId"`
	Filename  string    `json:"filename"`
	MediaType string    `json:"mediaType"`
	CreatedAt time.Time `json:"createdAt"`
	Text      string    `json:"text,omitempty"`
}

func (h *Handler) Upload(w http.ResponseWriter, r *http.Request, owner string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+(64<<10))
	form, err := r.MultipartReader()
	if err != nil {
		resumeError(w, http.StatusBadRequest, "invalid_upload", "Upload one file as multipart form data.")
		return
	}
	part, err := form.NextPart()
	if err != nil {
		multipartError(w, err)
		return
	}
	filename := part.FileName()
	if part.FormName() != "file" || !safeFilename(filename) {
		resumeError(w, http.StatusBadRequest, "invalid_upload", "Upload one valid file in the file field.")
		return
	}
	data, err := io.ReadAll(io.LimitReader(part, maxUpload+1))
	if err != nil {
		multipartError(w, err)
		return
	}
	if len(data) > maxUpload {
		resumeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "Choose a file no larger than 5 MiB.")
		return
	}
	if _, err := form.NextPart(); !errors.Is(err, io.EOF) {
		multipartError(w, err)
		return
	}

	select {
	case h.parsers <- struct{}{}:
		defer func() { <-h.parsers }()
	default:
		w.Header().Set("Retry-After", "1")
		resumeError(w, http.StatusTooManyRequests, "upload_busy", "Try again in a moment.")
		return
	}
	mediaType, text, err := extract(r.Context(), data)
	if err != nil {
		switch {
		case errors.Is(err, errNoText):
			resumeError(w, http.StatusUnprocessableEntity, "no_readable_text",
				"No readable text was found. Upload a DOCX or a PDF with selectable text.")
		case errors.Is(err, errTooMuch):
			resumeError(w, http.StatusUnprocessableEntity, "document_too_complex", "Choose a smaller or simpler document.")
		case errors.Is(err, errExtractor):
			resumeError(w, http.StatusServiceUnavailable, "pdf_unavailable", "PDF extraction is unavailable. Try a DOCX file.")
		default:
			resumeError(w, http.StatusUnprocessableEntity, "invalid_document", "Choose a readable PDF or DOCX document.")
		}
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	doc, err := h.save(ctx, owner, filename, mediaType, text, data)
	if err != nil {
		resumeDBError(w, "save", err)
		return
	}
	w.Header().Set("Location", "/api/v1/resumes/"+doc.ID)
	writeJSON(w, http.StatusCreated, doc)
}

func (h *Handler) save(ctx context.Context, owner, filename, mediaType, text string, data []byte) (document, error) {
	var doc document
	err := h.db.QueryRowContext(ctx, `
		WITH source AS (
			INSERT INTO profile_sources (user_id, kind)
			VALUES ($1, 'resume') RETURNING user_id, id
		), saved AS (
			INSERT INTO resumes (user_id, source_id, storage_key, filename, media_type, extracted_text)
			SELECT user_id, id, 'postgres:' || id::text, $2, $3, $4 FROM source
			RETURNING user_id, id, source_id, filename, media_type, created_at, extracted_text
		), original AS (
			INSERT INTO resume_documents (user_id, resume_id, content)
			SELECT user_id, id, $5 FROM saved RETURNING user_id, resume_id
		)
		SELECT id, source_id, filename, media_type, created_at, extracted_text FROM saved
		JOIN original ON original.user_id = saved.user_id AND original.resume_id = saved.id`,
		owner, filename, mediaType, text, data).
		Scan(&doc.ID, &doc.SourceID, &doc.Filename, &doc.MediaType, &doc.CreatedAt, &doc.Text)
	return doc, err
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request, owner string) {
	var id pgtype.UUID
	if id.Scan(r.PathValue("id")) != nil {
		resumeError(w, http.StatusNotFound, "resume_not_found", "Resume not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var doc document
	err := h.db.QueryRowContext(ctx, `
		SELECT id, source_id, filename, media_type, created_at, extracted_text
		FROM resumes WHERE user_id = $1 AND id = $2`, owner, id).
		Scan(&doc.ID, &doc.SourceID, &doc.Filename, &doc.MediaType, &doc.CreatedAt, &doc.Text)
	if errors.Is(err, sql.ErrNoRows) {
		resumeError(w, http.StatusNotFound, "resume_not_found", "Resume not found.")
		return
	}
	if err != nil {
		resumeDBError(w, "load", err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request, owner string) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	rows, err := h.db.QueryContext(ctx, `
		SELECT id, source_id, filename, media_type, created_at FROM resumes
		WHERE user_id = $1 ORDER BY created_at DESC, id DESC LIMIT 20`, owner)
	if err != nil {
		resumeDBError(w, "list", err)
		return
	}
	defer rows.Close()
	docs := make([]document, 0)
	for rows.Next() {
		var doc document
		if err := rows.Scan(&doc.ID, &doc.SourceID, &doc.Filename, &doc.MediaType, &doc.CreatedAt); err != nil {
			resumeDBError(w, "list", err)
			return
		}
		docs = append(docs, doc)
	}
	if err := rows.Err(); err != nil {
		resumeDBError(w, "list", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]document{"items": docs})
}

func multipartError(w http.ResponseWriter, err error) {
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		resumeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "Choose a file no larger than 5 MiB.")
		return
	}
	resumeError(w, http.StatusBadRequest, "invalid_upload", "Upload exactly one file.")
}

func resumeDBError(w http.ResponseWriter, operation string, err error) {
	slog.Error("resume database operation failed", "operation", operation, "error_type", fmt.Sprintf("%T", err))
	resumeError(w, http.StatusServiceUnavailable, "resume_unavailable", "Resume storage is temporarily unavailable.")
}

func resumeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
