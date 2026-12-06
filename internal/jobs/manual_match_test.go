package jobs

import (
	"strings"
	"testing"
)

func TestManualRequirementsUsePostingEvidence(t *testing.T) {
	description := "Required: JavaScript and SQL. Preferred: Docker."
	result, invalid := matchManualSkills(manualSkills{
		Required: []string{"SQL", "JavaScript"}, Preferred: []string{"sql", "Docker"},
	}, description)
	if invalid != "" || len(result) != 3 || result[0].Priority != "required" ||
		result[2].Priority != "preferred" || !strings.Contains(result[2].Evidence, "Docker") {
		t.Fatalf("unexpected manual requirements: %+v, %q", result, invalid)
	}
	if result, invalid := matchManualSkills(manualSkills{Required: []string{"Java"}}, description); result != nil || invalid != "Java" {
		t.Fatalf("a substring was accepted as a skill: %+v, %q", result, invalid)
	}
}
