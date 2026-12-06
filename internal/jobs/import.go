package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"careerpilot/internal/discovery"
	"careerpilot/internal/platform/greenhouse"
)

type postingMetadata struct {
	Provider    string                   `json:"provider,omitempty"`
	Location    string                   `json:"location,omitempty"`
	Departments []string                 `json:"departments,omitempty"`
	Salary      []greenhouse.SalaryRange `json:"salary,omitempty"`
	UpdatedAt   *time.Time               `json:"updatedAt,omitempty"`
}

type jobSource struct {
	URL        string    `json:"url"`
	Company    string    `json:"company,omitempty"`
	ObservedAt time.Time `json:"observedAt"`
	postingMetadata
}

type importPreview struct {
	ID          string    `json:"importId"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Source      jobSource `json:"source"`
}

func (h *Handler) Import(w http.ResponseWriter, r *http.Request, owner string) {
	url, ok := readImportURL(w, r)
	if !ok {
		return
	}
	select {
	case h.imports <- struct{}{}:
		defer func() { <-h.imports }()
	default:
		fail(w, http.StatusTooManyRequests, "import_busy", "Job import is busy. Try again shortly.")
		return
	}
	posting, err := h.greenhouse.Fetch(r.Context(), url)
	switch {
	case errors.Is(err, greenhouse.ErrUnsupportedLink):
		fail(w, http.StatusUnprocessableEntity, "unsupported_job_link", "Use a Greenhouse job link or paste the description below.")
		return
	case errors.Is(err, greenhouse.ErrNotFound):
		fail(w, http.StatusNotFound, "posting_not_found", "This posting may have closed or moved. Check the link or paste the description.")
		return
	case err != nil:
		fail(w, http.StatusBadGateway, "job_board_unavailable", "Greenhouse did not return the posting. Try again or paste the description.")
		return
	}

	preview := importPreview{
		Title: posting.Title, Description: posting.Description,
		Source: jobSource{
			URL: posting.SourceURL, Company: posting.Company,
			postingMetadata: postingMetadata{
				Provider: "Greenhouse", Location: posting.Location, Departments: posting.Departments,
				Salary: posting.Salary, UpdatedAt: posting.UpdatedAt,
			},
		},
	}
	h.stageImport(w, r, owner, preview, nil)
}

func (h *Handler) ImportDiscovered(catalog *discovery.Handler) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, r *http.Request, owner string) {
		url, ok := readImportURL(w, r)
		if !ok {
			return
		}
		posting, provider, observedAt, found := catalog.Find(url)
		if !found {
			fail(w, http.StatusNotFound, "discovered_posting_not_found", "This listing is no longer in the current results. Reopen Job Discovery or paste its description.")
			return
		}
		preview := importPreview{
			Title: posting.Title, Description: posting.Description,
			Source: jobSource{
				URL: posting.URL, Company: posting.Company,
				postingMetadata: postingMetadata{Provider: provider, Location: posting.Location},
			},
		}
		h.stageImport(w, r, owner, preview, &observedAt)
	}
}

func readImportURL(w http.ResponseWriter, r *http.Request) (string, bool) {
	var input struct {
		URL string `json:"url"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) || input.URL == "" {
		fail(w, http.StatusBadRequest, "invalid_import", "Enter a job posting link.")
		return "", false
	}
	return input.URL, true
}

func (h *Handler) stageImport(w http.ResponseWriter, r *http.Request, owner string, preview importPreview, observedAt *time.Time) {
	metadata, err := json.Marshal(preview.Source.postingMetadata)
	if err != nil {
		unavailable(w, "encode job import", err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	err = h.db.QueryRowContext(ctx, `
		INSERT INTO job_imports (user_id, source_url, company, metadata, observed_at)
		VALUES ($1, $2, NULLIF($3, ''), $4::jsonb, COALESCE($5::timestamptz, now()))
		ON CONFLICT (user_id) DO UPDATE
		SET id = EXCLUDED.id, source_url = EXCLUDED.source_url, company = EXCLUDED.company,
			metadata = EXCLUDED.metadata, observed_at = EXCLUDED.observed_at
		RETURNING id, observed_at`, owner, preview.Source.URL, preview.Source.Company, metadata, observedAt).
		Scan(&preview.ID, &preview.Source.ObservedAt)
	if err != nil {
		unavailable(w, "save job import", err)
		return
	}
	send(w, http.StatusOK, preview)
}
