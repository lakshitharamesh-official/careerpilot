package resume

import "testing"

func TestReviewTextRecognizesHeadingsAndContactDetails(t *testing.T) {
	report := reviewText("me+jobs@example.invalid\nTECHNICAL SKILLS: Go, SQL\nInternships\nBuilt an internal tool\nEducation\nSchool")
	want := map[string]string{"Skills": "TECHNICAL SKILLS", "Experience": "Internships", "Education": "Education"}
	for _, check := range report.Checks {
		switch check.Label {
		case "Email address":
			if !check.Detected {
				t.Fatal("expected email to be detected")
			}
		case "Projects":
			if check.Detected || check.Guidance == "" {
				t.Fatalf("unexpected projects check: %+v", check)
			}
		default:
			if !check.Detected || check.Evidence != want[check.Label] {
				t.Fatalf("unexpected section check: %+v", check)
			}
		}
	}
	if report.WordCount == 0 || len(report.Checks) != 5 {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestReviewTextIgnoresProseAndIncompleteEmail(t *testing.T) {
	report := reviewText("I developed skills through projects and education.\nEmail me at test@localhost.")
	for _, check := range report.Checks {
		if check.Detected {
			t.Fatalf("unexpected detection: %+v", check)
		}
	}
}
