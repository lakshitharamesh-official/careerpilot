package jobs

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"careerpilot/internal/skillmention"
)

const maxDraftBytes = 256 << 10

type draftRequest struct {
	JobID             string  `json:"jobId"`
	Text              *string `json:"text,omitempty"`
	BatchItemID       string  `json:"batchItemId,omitempty"`
	PreviousVersionID string  `json:"previousVersionId,omitempty"`
}

type draftReport struct {
	Keywords      keywordReport `json:"keywords"`
	Coverage      *int          `json:"coverage"`
	MatchedWeight int           `json:"matchedWeight"`
	TotalWeight   int           `json:"totalWeight"`
	Questions     []prepPrompt  `json:"questions"`
}

type prepPrompt struct {
	Skill    string `json:"skill"`
	Question string `json:"question"`
}

func readDraft(w http.ResponseWriter, r *http.Request) (draftRequest, bool) {
	var input draftRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 6*maxDraftBytes+1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		fail(w, http.StatusBadRequest, "invalid_draft", "Send one job and draft.")
		return draftRequest{}, false
	}
	if input.Text != nil && (strings.TrimSpace(*input.Text) == "" || len(*input.Text) > maxDraftBytes || strings.ContainsRune(*input.Text, 0)) {
		fail(w, http.StatusUnprocessableEntity, "invalid_draft", "Enter resume text up to 256 KiB.")
		return draftRequest{}, false
	}
	return input, true
}

func (h *Handler) Tailor(w http.ResponseWriter, r *http.Request, owner string) {
	input, ok := readDraft(w, r)
	if !ok {
		return
	}
	target, ok := h.resumeJobForRequest(w, r, owner, input.JobID)
	if !ok {
		return
	}
	text, reordered := target.Text, false
	if input.Text == nil {
		text, reordered = tailorText(target.Text, target.Requirements)
	} else {
		text = *input.Text
	}
	send(w, http.StatusOK, map[string]any{
		"text": text, "jobTitle": target.JobTitle, "reordered": reordered, "report": reportDraft(text, target),
	})
}

func reportDraft(text string, target resumeJob) draftReport {
	keywords := checkKeywords(text, target.Requirements, target.Confirmed)
	report := draftReport{Keywords: keywords, Questions: []prepPrompt{}}
	for _, group := range [][]keywordCheck{keywords.Found, keywords.Review} {
		for _, check := range group {
			weight := requirementWeight(check.Priority)
			report.TotalWeight += weight
			if check.ResumeExcerpt != "" {
				report.MatchedWeight += weight
			}
		}
	}
	if report.TotalWeight > 0 {
		coverage := (100*report.MatchedWeight + report.TotalWeight/2) / report.TotalWeight
		report.Coverage = &coverage
	}
	for _, priority := range []string{"required", "preferred"} {
		for _, group := range [][]keywordCheck{keywords.Found, keywords.Review} {
			for _, check := range group {
				if check.Priority != priority {
					continue
				}
				question := "How would you approach a task that requires " + check.Name + "? How would you verify your solution?"
				if check.ResumeExcerpt != "" {
					question = "Describe a specific time you used " + check.Name + ". What did you contribute, and how did you verify the result?"
				}
				report.Questions = append(report.Questions, prepPrompt{Skill: check.Name, Question: question})
				if len(report.Questions) == 3 {
					return report
				}
			}
		}
	}
	return report
}

func requirementWeight(priority string) int {
	if priority == "required" {
		return 2
	}
	return 1
}

type resumeSection struct {
	text   string
	order  int
	weight int
}

func tailorText(text string, requirements []requirement) (string, bool) {
	lines := strings.Split(text, "\n")
	var boundaries []int
	for i, line := range lines {
		if isResumeHeading(line) {
			boundaries = append(boundaries, i)
		}
	}
	if len(boundaries) < 2 || len(requirements) == 0 {
		return text, false
	}
	type weightedSkill struct {
		pattern *regexp.Regexp
		weight  int
	}
	skills := make([]weightedSkill, 0, len(requirements))
	for _, skill := range requirements {
		if strings.TrimSpace(skill.Name) != "" {
			skills = append(skills, weightedSkill{skillmention.Pattern(skill.Name), requirementWeight(skill.Priority)})
		}
	}
	sections := make([]resumeSection, 0, len(boundaries))
	for i, start := range boundaries {
		end := len(lines)
		if i+1 < len(boundaries) {
			end = boundaries[i+1]
		}
		block := strings.Trim(strings.Join(lines[start:end], "\n"), "\r\n")
		normalized := compact(block)
		section := resumeSection{text: block, order: i}
		for _, skill := range skills {
			if skill.pattern.MatchString(normalized) {
				section.weight += skill.weight
			}
		}
		sections = append(sections, section)
	}
	sort.SliceStable(sections, func(i, j int) bool { return sections[i].weight > sections[j].weight })
	for i, section := range sections {
		if section.order != i {
			parts := make([]string, 0, len(sections)+1)
			if header := strings.Trim(strings.Join(lines[:boundaries[0]], "\n"), "\r\n"); header != "" {
				parts = append(parts, header)
			}
			for _, block := range sections {
				parts = append(parts, block.text)
			}
			draft := strings.Join(parts, "\n\n")
			if len(draft) <= maxDraftBytes {
				return draft, true
			}
			return text, false
		}
	}
	return text, false
}

func isResumeHeading(line string) bool {
	name, _, _ := strings.Cut(line, ":")
	switch strings.ToLower(compact(strings.Trim(name, " \r\t•–—-"))) {
	case "summary", "professional summary", "profile", "objective",
		"skills", "technical skills", "key skills", "core skills", "tools and technologies",
		"experience", "work experience", "professional experience", "employment history", "work history", "internships",
		"education", "academic background", "projects", "selected projects", "academic projects", "personal projects",
		"certifications", "awards", "publications", "volunteering", "languages", "interests", "achievements":
		return true
	default:
		return false
	}
}
