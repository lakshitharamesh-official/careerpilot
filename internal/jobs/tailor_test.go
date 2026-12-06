package jobs

import (
	"strings"
	"testing"
)

func TestTailorKeepsSourceTextAndPromotesRelevantSections(t *testing.T) {
	original := "Jordan Example\njordan@example.invalid\n\nEducation\nExample College\n\nWork Experience\nMaintained Docker services\nLed testing work\n\nSkills: Java"
	draft, changed := tailorText(original, []requirement{{Name: "Docker", Priority: "required"}, {Name: "Java", Priority: "preferred"}})
	want := "Jordan Example\njordan@example.invalid\n\nWork Experience\nMaintained Docker services\nLed testing work\n\nSkills: Java\n\nEducation\nExample College"
	if !changed || draft != want {
		t.Fatalf("unexpected tailored text: %q", draft)
	}
	if unchanged, moved := tailorText(original, []requirement{{Name: "Kubernetes", Priority: "required"}}); moved || unchanged != original {
		t.Fatal("changed the text without evidence of overlap")
	}
}

func TestTailoredDraftCoverageAndQuestionsUseEvidence(t *testing.T) {
	target := resumeJob{Requirements: []requirement{
		{Name: "Docker", Priority: "required"},
		{Name: "Java", Priority: "required"},
		{Name: "SQL", Priority: "preferred"},
	}}
	report := reportDraft("Built a Docker deployment and wrote SQL reports.", target)
	if report.Coverage == nil || *report.Coverage != 60 || report.MatchedWeight != 3 || report.TotalWeight != 5 {
		t.Fatalf("unexpected weighted score: %+v", report)
	}
	if len(report.Questions) != 3 || report.Questions[1].Skill != "Java" ||
		!strings.HasPrefix(report.Questions[1].Question, "How would you approach") {
		t.Fatalf("missing skill should get a hypothetical question: %+v", report.Questions)
	}
	if empty := reportDraft("Text", resumeJob{}); empty.Coverage != nil || len(empty.Questions) > 0 {
		t.Fatal("generated a score or questions without skill requirements")
	}
}
