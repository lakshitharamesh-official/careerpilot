package jobexperience

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	yearsPattern  = regexp.MustCompile(`(?i)(?:^|[^0-9.])([0-9]{1,2}(?:\.[0-9]+)?)(?:\s*(?:-|–|—|to)\s*[0-9]{1,2}(?:\.[0-9]+)?)?\s*\+?\s*(?:years?|yrs?)\s*\+?\s+(?:of\s+)?((?:[a-z][a-z-]*\s+){0,4})experience\b`)
	scopedSuffix  = regexp.MustCompile(`(?i)^\s*(?:in|with|as|using|working|developing|building|managing|supporting|across|at|on)\b`)
	optionalWords = regexp.MustCompile(`(?i)\b(?:preferred|nice to have|nice-to-have|desirable|bonus|optional|up to|at most|less than|no more than|or equivalent|in lieu of)\b`)
)

type Requirement struct {
	MinimumMonths int    `json:"minimumMonths"`
	Evidence      string `json:"evidence"`
}

type Check struct {
	Overall    *Requirement `json:"overall"`
	Scoped     *Requirement `json:"scoped"`
	Candidate  *int         `json:"candidateMonths"`
	Comparison string       `json:"comparison"`
}

func Compare(description string, months *int) Check {
	result := Check{Candidate: months, Comparison: "no_overall_minimum"}
	optionalSection := false
	for _, sourceLine := range strings.Split(description, "\n") {
		line := strings.Join(strings.Fields(sourceLine), " ")
		heading := strings.ToLower(strings.Trim(line, "•-* :"))
		switch heading {
		case "preferred", "preferred qualifications", "desired qualifications", "nice to have", "bonus points", "nice-to-have":
			optionalSection = true
			continue
		case "requirements", "required qualifications", "minimum qualifications", "qualifications", "required skills", "responsibilities", "about you":
			optionalSection = false
			continue
		}
		if optionalSection || optionalWords.MatchString(line) {
			continue
		}
		for _, match := range yearsPattern.FindAllStringSubmatchIndex(line, -1) {
			years, err := strconv.ParseFloat(line[match[2]:match[3]], 64)
			if err != nil || years > 60 {
				continue
			}
			requirement := &Requirement{
				MinimumMonths: int(math.Round(years * 12)),
				Evidence:      line,
			}
			qualifier := strings.ToLower(strings.TrimSpace(line[match[4]:match[5]]))
			overall := qualifier == "" || qualifier == "overall" || qualifier == "total" ||
				qualifier == "professional" || qualifier == "work" || qualifier == "industry"
			if !overall || scopedSuffix.MatchString(line[match[1]:]) {
				if result.Scoped == nil {
					result.Scoped = requirement
				}
			} else if result.Overall == nil || requirement.MinimumMonths > result.Overall.MinimumMonths {
				result.Overall = requirement
			}
		}
	}
	if result.Overall != nil {
		switch {
		case months == nil:
			result.Comparison = "profile_total_missing"
		case *months >= result.Overall.MinimumMonths:
			result.Comparison = "meets_minimum"
		default:
			result.Comparison = "below_minimum"
		}
	}
	return result
}
