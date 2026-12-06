package profile

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

func (h *Handler) Experience(w http.ResponseWriter, r *http.Request, owner string) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var months *int
	err := h.db.QueryRowContext(ctx, "SELECT experience_months FROM candidate_profiles WHERE user_id = $1", owner).Scan(&months)
	if err != nil {
		unavailable(w)
		return
	}
	send(w, http.StatusOK, map[string]*int{"months": months})
}

func (h *Handler) SetExperience(w http.ResponseWriter, r *http.Request, owner string) {
	var input struct {
		Months json.RawMessage `json:"months"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	var months *int
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) ||
		json.Unmarshal(input.Months, &months) != nil || (months != nil && (*months < 0 || *months > 720)) {
		fail(w, http.StatusUnprocessableEntity, "invalid_experience", "Enter a total between zero and 60 years.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	err := h.db.QueryRowContext(ctx, `
		UPDATE candidate_profiles SET experience_months = $2, updated_at = now()
		WHERE user_id = $1 RETURNING experience_months`, owner, months).Scan(&months)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "profile_not_found", "Profile not found.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	send(w, http.StatusOK, map[string]*int{"months": months})
}
