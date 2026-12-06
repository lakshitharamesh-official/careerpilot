package jobs

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"careerpilot/internal/jobexperience"
	"github.com/jackc/pgx/v5/pgtype"
)

func (h *Handler) Experience(w http.ResponseWriter, r *http.Request, owner string) {
	var jobID pgtype.UUID
	if jobID.Scan(r.PathValue("id")) != nil {
		fail(w, http.StatusNotFound, "job_not_found", "Saved job not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var description string
	var months *int
	err := h.db.QueryRowContext(ctx, `
		SELECT j.description, p.experience_months FROM jobs j
		JOIN candidate_profiles p ON p.user_id = j.user_id
		WHERE j.user_id = $1 AND j.id = $2`, owner, jobID).Scan(&description, &months)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "job_not_found", "Saved job not found.")
	case err != nil:
		unavailable(w, "check work experience", err)
	default:
		send(w, http.StatusOK, jobexperience.Compare(description, months))
	}
}
