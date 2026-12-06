package jobs

import (
	"strings"
	"testing"
)

func TestResumeKeywordComparison(t *testing.T) {
	text := "Built a dashboard with JavaScript. Experience with SQL and Amazon\nWeb Services."
	requirements := []requirement{
		{Name: "Java", Priority: "required", Evidence: "Java required"},
		{Name: "SQL", Priority: "required", Evidence: "SQL required"},
		{Name: "Docker", Priority: "preferred", Evidence: "Docker preferred"},
		{Name: "Amazon Web Services", Priority: "preferred", Evidence: "Amazon Web Services preferred"},
	}
	result := checkKeywords(text, requirements, []string{" sql ", "JAVA"})
	if len(result.Found) != 2 || len(result.Review) != 2 {
		t.Fatalf("unexpected keyword report: %+v", result)
	}
	if sql := result.Found[0]; sql.Name != "SQL" || !sql.InProfile || !strings.Contains(sql.ResumeExcerpt, "SQL") {
		t.Fatalf("unexpected SQL evidence: %+v", sql)
	}
	if aws := result.Found[1]; aws.Name != "Amazon Web Services" || !strings.Contains(aws.ResumeExcerpt, "Amazon Web Services") {
		t.Fatalf("wrapped phrase not detected: %+v", aws)
	}
	if !result.Review[0].InProfile || result.Review[0].Name != "Java" || result.Review[1].InProfile {
		t.Fatalf("profile support should distinguish missing resume wording from a skill gap: %+v", result.Review)
	}
}
