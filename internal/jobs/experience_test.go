package jobs

import (
	"careerpilot/internal/jobexperience"
	"strings"
	"testing"
)

func TestExperienceComparesOverallMinimumAndShowsScopedRequirements(t *testing.T) {
	job := "Required qualifications\n3–5 years of professional experience.\n2 years of experience with Kubernetes.\nPreferred qualifications\n8 years of experience."
	short, enough := 24, 36
	for _, tc := range []struct {
		months *int
		status string
	}{{nil, "profile_total_missing"}, {&short, "below_minimum"}, {&enough, "meets_minimum"}} {
		result := jobexperience.Compare(job, tc.months)
		if result.Comparison != tc.status || result.Overall == nil || result.Overall.MinimumMonths != 36 ||
			!strings.Contains(result.Overall.Evidence, "3–5 years") ||
			result.Scoped == nil || !strings.Contains(result.Scoped.Evidence, "Kubernetes") {
			t.Fatalf("unexpected experience check: %+v", result)
		}
	}
}

func TestExperienceDoesNotTreatScopedOrOptionalYearsAsOverallRequirement(t *testing.T) {
	months := 120
	job := "At least 2 years of backend engineering experience.\nUp to 3 years of experience.\n5 years of work experience preferred."
	result := jobexperience.Compare(job, &months)
	if result.Overall != nil || result.Comparison != "no_overall_minimum" || result.Scoped == nil {
		t.Fatalf("unexpected experience requirement: %+v", result)
	}
}
