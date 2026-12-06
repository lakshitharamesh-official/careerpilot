package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

type roadmapStep struct {
	Title string `json:"title"`
	Task  string `json:"task"`
}

func (h *Handler) Roadmap(w http.ResponseWriter, r *http.Request, owner string) {
	id := r.PathValue("id")
	var jobID pgtype.UUID
	if jobID.Scan(id) != nil {
		fail(w, http.StatusNotFound, "job_not_found", "Saved job not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	data, err := h.snapshot(ctx, owner, id)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "job_not_found", "Saved job not found.")
		return
	}
	if err != nil {
		unavailable(w, "load roadmap inputs", err)
		return
	}
	if data.Previous == nil {
		fail(w, http.StatusConflict, "job_not_analyzed", "Analyze this saved job to identify gaps first.")
		return
	}
	var prior matchResult
	if err := json.Unmarshal(data.Previous, &prior); err != nil {
		unavailable(w, "load roadmap requirements", err)
		return
	}
	current := score(append(prior.Matched, prior.Missing...), data.Skills, data.Revision, prior.Model)
	send(w, http.StatusOK, map[string]any{
		"matched": current.Matched, "missing": current.Missing, "steps": buildRoadmap(current.Missing),
	})
}

func buildRoadmap(missing []requirement) []roadmapStep {
	gaps := make([]string, 0, 3)
	for _, priority := range []string{"required", "preferred"} {
		for _, skill := range missing {
			if skill.Priority == priority && len(gaps) < 3 {
				gaps = append(gaps, skill.Name)
			}
		}
	}
	if len(gaps) == 0 {
		return []roadmapStep{}
	}
	primary, practice := gaps[0], gaps[min(1, len(gaps)-1)]
	return []roadmapStep{
		{"Learn the first gap", "Pick one basic workflow using " + primary + ". Follow a small example, then repeat it on your own and note where you got stuck."},
		{"Build a repeatable exercise", "Use " + practice + " to complete a small task similar to one in the posting. Record the steps and how you checked the result."},
		{"Complete a small project", "Choose a task from the posting and practice " + strings.Join(gaps, ", ") + " where they fit. Keep the scope small and save a working example or write-up."},
		{"Prepare your evidence", "Explain what you built, what you personally did, and what you verified. Update your resume with the work you actually completed and practice explaining one trade-off."},
	}
}
