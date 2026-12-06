package discovery

import "testing"

func TestRankUsesConfirmedSkillsAndFilters(t *testing.T) {
	items := []Listing{
		{Title: "Frontend engineer", Location: "Remote", URL: "https://example.invalid/1", Description: "JavaScript and a chance to go further"},
		{Title: "Backend engineer", Location: "Bengaluru, India", URL: "https://example.invalid/2", Description: "Java and SQL"},
		{Title: "Go engineer", Location: "Remote", URL: "https://example.invalid/3", Description: "Golang and SQL"},
	}
	skills := compileSkills([]string{"Java", "Go", "SQL"})
	jobs := rankJobs(items, skills, jobFilters{}, false)
	if len(jobs) != 2 || jobs[0].Title != "Go engineer" || len(jobs[0].MatchedSkills) != 2 {
		t.Fatalf("unexpected recommendations: %+v", jobs)
	}
	filtered := rankJobs(items, skills, jobFilters{Role: "backend", Location: "india"}, false)
	if len(filtered) != 1 || filtered[0].Title != "Backend engineer" {
		t.Fatalf("filters did not apply: %+v", filtered)
	}
}
