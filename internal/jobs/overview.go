package jobs

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

func (h *Handler) Overview(w http.ResponseWriter, r *http.Request, owner string) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var summary []byte
	err := h.db.QueryRowContext(ctx, `
		SELECT jsonb_build_object(
			'sections', jsonb_build_object(
				'skills', EXISTS (SELECT 1 FROM candidate_skills WHERE user_id = $1),
				'experience', EXISTS (SELECT 1 FROM experiences WHERE user_id = $1),
				'education', EXISTS (SELECT 1 FROM education WHERE user_id = $1),
				'projects', EXISTS (SELECT 1 FROM projects WHERE user_id = $1)
			),
			'resumeCount', (SELECT count(*) FROM resumes WHERE user_id = $1),
			'topMatch', (
				SELECT jsonb_build_object(
					'title', COALESCE(j.title, ''), 'company', COALESCE(j.company, ''),
					'score', m.score, 'missing', COALESCE(m.explanation -> 'missing', '[]'::jsonb)
				)
				FROM job_matches m
				JOIN jobs j ON j.user_id = m.user_id AND j.id = m.job_id AND j.version = m.job_version
				JOIN candidate_profiles p ON p.user_id = m.user_id AND p.revision = m.profile_revision
				WHERE m.user_id = $1 AND m.score IS NOT NULL AND m.rules_version = $2
				ORDER BY m.score DESC, m.created_at DESC, m.id DESC LIMIT 1
			)
		)`, owner, rulesVersion).Scan(&summary)
	if err != nil {
		unavailable(w, "load overview", err)
		return
	}
	send(w, http.StatusOK, json.RawMessage(summary))
}
