package jobs

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"careerpilot/internal/skillmention"
)

const manualRequirementsModel = "manual"

type manualSkills struct {
	Required  []string `json:"required"`
	Preferred []string `json:"preferred"`
}

func (h *Handler) MatchManually(w http.ResponseWriter, r *http.Request, owner string) {
	var input manualSkills
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 48<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) ||
		len(input.Required)+len(input.Preferred) > maxRequirements {
		fail(w, http.StatusUnprocessableEntity, "invalid_requirements", "Enter up to 40 skill names from the posting.")
		return
	}

	id := r.PathValue("id")
	data, ok := h.loadMatchInputs(w, r, owner, id)
	if !ok {
		return
	}
	if data.Previous != nil {
		fail(w, http.StatusConflict, "job_already_analyzed", "This job already has analyzed requirements. Open its existing match.")
		return
	}
	requirements, invalid := matchManualSkills(input, data.Description)
	if invalid != "" {
		fail(w, http.StatusUnprocessableEntity, "skill_not_in_posting", "Copy the skill name as it appears in the job description: "+invalid)
		return
	}
	if len(requirements) == 0 {
		fail(w, http.StatusUnprocessableEntity, "invalid_requirements", "Enter at least one skill from the posting.")
		return
	}
	h.persistMatch(w, r, owner, id, data, score(requirements, data.Skills, data.Revision, manualRequirementsModel))
}

func matchManualSkills(input manualSkills, description string) ([]requirement, string) {
	lines := strings.Split(description, "\n")
	for i, line := range lines {
		lines[i] = compact(line)
	}
	flattened := compact(description)
	seen := make(map[string]bool)
	var result []requirement
	for _, group := range []struct {
		names    []string
		priority string
	}{{input.Required, "required"}, {input.Preferred, "preferred"}} {
		for _, raw := range group.names {
			name := compact(raw)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if seen[key] {
				continue
			}
			if len(name) > 240 || strings.ContainsRune(name, 0) {
				return nil, "Use a shorter skill name."
			}
			evidence := findKeywordExcerpt(skillmention.Pattern(name), lines, flattened)
			if evidence == "" {
				return nil, name
			}
			seen[key] = true
			result = append(result, requirement{Name: name, Priority: group.priority, Evidence: evidence})
		}
	}
	return result, ""
}
