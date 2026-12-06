package resume

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

type textCheck struct {
	Label    string `json:"label"`
	Detected bool   `json:"detected"`
	Evidence string `json:"evidence,omitempty"`
	Guidance string `json:"guidance,omitempty"`
}

type reviewReport struct {
	WordCount int         `json:"wordCount"`
	Checks    []textCheck `json:"checks"`
}

var emailPattern = regexp.MustCompile(`(?i)[a-z0-9._%+-]+@[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+`)

var resumeSections = []struct {
	label   string
	aliases []string
	hint    string
}{
	{"Skills", []string{"skills", "technical skills", "core skills", "key skills", "technical competencies", "tools and technologies"},
		"Use a clear Skills heading if you list relevant tools, languages, or technologies."},
	{"Experience", []string{"experience", "work experience", "professional experience", "employment history", "work history", "internship", "internships", "internship experience"},
		"If you have work, internship, or volunteer experience, group it under a recognizable heading."},
	{"Education", []string{"education", "academic background", "academic qualifications", "educational qualifications"},
		"Use a clear Education heading if you include degrees or other formal studies."},
	{"Projects", []string{"projects", "selected projects", "personal projects", "academic projects", "technical projects"},
		"If projects support your application, give them a clear heading and describe your contribution."},
}

func reviewText(text string) reviewReport {
	report := reviewReport{WordCount: len(strings.Fields(text))}
	email := textCheck{Label: "Email address", Detected: emailPattern.MatchString(text)}
	if email.Detected {
		email.Evidence = "An email address was detected in the extracted text."
	} else {
		email.Guidance = "Check that your email address is selectable text and appears in the resume preview."
	}
	report.Checks = append(report.Checks, email)

	headings := make(map[string]string)
	for _, line := range strings.Split(text, "\n") {
		line = strings.Trim(line, " \t\r•–—-")
		heading, _, _ := strings.Cut(line, ":")
		heading = strings.Join(strings.Fields(heading), " ")
		if heading != "" && len(heading) <= 64 {
			key := strings.ToLower(strings.ReplaceAll(heading, "&", " and "))
			key = strings.Join(strings.Fields(key), " ")
			if _, exists := headings[key]; !exists {
				headings[key] = heading
			}
		}
	}
	for _, section := range resumeSections {
		check := textCheck{Label: section.label}
		for _, alias := range section.aliases {
			if heading, ok := headings[alias]; ok {
				check.Detected = true
				check.Evidence = heading
				break
			}
		}
		if !check.Detected {
			check.Guidance = section.hint
		}
		report.Checks = append(report.Checks, check)
	}
	return report
}

func (h *Handler) Review(w http.ResponseWriter, r *http.Request, owner string) {
	var id pgtype.UUID
	if id.Scan(r.PathValue("id")) != nil {
		resumeError(w, http.StatusNotFound, "resume_not_found", "Resume not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	var text string
	err := h.db.QueryRowContext(ctx, `
		SELECT extracted_text FROM resumes WHERE user_id = $1 AND id = $2`, owner, id).Scan(&text)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		resumeError(w, http.StatusNotFound, "resume_not_found", "Resume not found.")
	case err != nil:
		resumeDBError(w, "review", err)
	default:
		writeJSON(w, http.StatusOK, reviewText(text))
	}
}
