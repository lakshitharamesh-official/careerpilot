package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"careerpilot/internal/skillmention"
	"github.com/jackc/pgx/v5/pgtype"
)

type keywordCheck struct {
	Name          string `json:"name"`
	Priority      string `json:"priority"`
	JobEvidence   string `json:"jobEvidence"`
	ResumeExcerpt string `json:"resumeExcerpt,omitempty"`
	InProfile     bool   `json:"inProfile"`
}

type keywordReport struct {
	Found  []keywordCheck `json:"found"`
	Review []keywordCheck `json:"review"`
}

type resumeJob struct {
	Text         string
	JobTitle     string
	SourceURL    string
	JobVersion   int64
	Requirements []requirement
	Confirmed    []string
}

var errJobNotAnalyzed = errors.New("job has no current analysis")

func (h *Handler) ResumeKeywords(w http.ResponseWriter, r *http.Request, owner string) {
	target, ok := h.resumeJobForRequest(w, r, owner, r.URL.Query().Get("jobId"))
	if ok {
		send(w, http.StatusOK, checkKeywords(target.Text, target.Requirements, target.Confirmed))
	}
}

func (h *Handler) resumeJobForRequest(w http.ResponseWriter, r *http.Request, owner, jobID string) (resumeJob, bool) {
	var resumeUUID, jobUUID pgtype.UUID
	if resumeUUID.Scan(r.PathValue("id")) != nil || jobUUID.Scan(jobID) != nil {
		fail(w, http.StatusNotFound, "resume_or_job_not_found", "Resume or saved job not found.")
		return resumeJob{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	target, err := h.loadResumeJob(ctx, owner, resumeUUID, jobUUID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "resume_or_job_not_found", "Resume or saved job not found.")
	case errors.Is(err, errJobNotAnalyzed):
		fail(w, http.StatusConflict, "job_not_analyzed", "Analyze this saved job on the Jobs page before tailoring or checking keywords.")
	case err != nil:
		unavailable(w, "load resume and job requirements", err)
	default:
		return target, true
	}
	return resumeJob{}, false
}

func (h *Handler) loadResumeJob(ctx context.Context, owner string, resumeID, jobID pgtype.UUID) (resumeJob, error) {
	var target resumeJob
	var cached, skills []byte
	err := h.db.QueryRowContext(ctx, `
		SELECT r.extracted_text, COALESCE(NULLIF(j.title, ''), left(j.description, 72)), j.version, COALESCE(j.source_url, ''),
		    (SELECT m.explanation FROM job_matches m
		     WHERE m.user_id = j.user_id AND m.job_id = j.id AND m.job_version = j.version
		       AND m.rules_version = $4
		     ORDER BY m.profile_revision DESC, m.created_at DESC LIMIT 1),
		    COALESCE((SELECT jsonb_agg(s.canonical_name)
		      FROM candidate_skills cs JOIN skills s ON s.id = cs.skill_id WHERE cs.user_id = r.user_id), '[]'::jsonb)
		FROM resumes r JOIN jobs j ON r.user_id = j.user_id
		WHERE r.user_id = $1 AND r.id = $2 AND j.id = $3`, owner, resumeID, jobID, rulesVersion).
		Scan(&target.Text, &target.JobTitle, &target.JobVersion, &target.SourceURL, &cached, &skills)
	if err != nil {
		return resumeJob{}, err
	}
	if cached == nil {
		return resumeJob{}, errJobNotAnalyzed
	}
	var match matchResult
	if err := json.Unmarshal(cached, &match); err != nil {
		return resumeJob{}, err
	}
	if err := json.Unmarshal(skills, &target.Confirmed); err != nil {
		return resumeJob{}, err
	}
	target.Requirements = append(match.Matched, match.Missing...)
	return target, nil
}

func checkKeywords(text string, requirements []requirement, confirmed []string) keywordReport {
	report := keywordReport{Found: []keywordCheck{}, Review: []keywordCheck{}}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = compact(line)
	}
	flattened := compact(text)
	profile := make(map[string]bool, len(confirmed))
	for _, skill := range confirmed {
		profile[strings.ToLower(compact(skill))] = true
	}
	// Keep required skills first in each card.
	for _, priority := range []string{"required", "preferred"} {
		for _, skill := range requirements {
			if skill.Priority != priority || strings.TrimSpace(skill.Name) == "" {
				continue
			}
			check := keywordCheck{
				Name: skill.Name, Priority: priority, JobEvidence: skill.Evidence,
				InProfile: profile[strings.ToLower(compact(skill.Name))],
			}
			check.ResumeExcerpt = findKeywordExcerpt(skillmention.Pattern(skill.Name), lines, flattened)
			if check.ResumeExcerpt == "" {
				report.Review = append(report.Review, check)
				continue
			}
			report.Found = append(report.Found, check)
		}
	}
	return report
}

func findKeywordExcerpt(pattern *regexp.Regexp, lines []string, flattened string) string {
	for _, line := range lines {
		if found := pattern.FindStringSubmatchIndex(line); found != nil {
			return keywordExcerpt(line, found[4], found[5])
		}
	}
	if found := pattern.FindStringSubmatchIndex(flattened); found != nil {
		return keywordExcerpt(flattened, found[4], found[5])
	}
	return ""
}

func keywordExcerpt(text string, start, end int) string {
	const contextLength = 55
	before := []rune(text[:start])
	after := []rune(text[end:])
	prefix, suffix := "", ""
	if len(before) > contextLength {
		before = before[len(before)-contextLength:]
		prefix = "…"
	}
	if len(after) > contextLength {
		after = after[:contextLength]
		suffix = "…"
	}
	return prefix + strings.TrimSpace(string(before)+text[start:end]+string(after)) + suffix
}
