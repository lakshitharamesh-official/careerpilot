package discovery

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"careerpilot/internal/jobexperience"
	"careerpilot/internal/skillmention"
	"golang.org/x/sync/singleflight"
)

type Handler struct {
	db     *sql.DB
	client *http.Client
	mu     sync.Mutex
	cache  catalog
	load   singleflight.Group
}

type catalog struct {
	Feeds     []feed
	FetchedAt time.Time
}

func New(db *sql.DB) *Handler {
	return &Handler{
		db: db,
		client: &http.Client{
			Timeout:       9 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// The shared catalog contains only public job data and refreshes at most hourly.
func (h *Handler) listings(ctx context.Context) (catalog, bool) {
	h.mu.Lock()
	cached := h.cache
	h.mu.Unlock()
	if time.Since(cached.FetchedAt) < time.Hour {
		return cached, true
	}

	done := h.load.DoChan("public-listings", func() (any, error) {
		h.mu.Lock()
		cached := h.cache
		h.mu.Unlock()
		if time.Since(cached.FetchedAt) < time.Hour {
			return cached, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		current := catalog{Feeds: loadFeeds(ctx, h.client), FetchedAt: time.Now().UTC()}
		for _, feed := range current.Feeds {
			if feed.Err != nil {
				slog.Warn("job discovery source failed", "source", feed.Name, "error", feed.Err)
			}
		}
		h.mu.Lock()
		h.cache = current
		h.mu.Unlock()
		return current, nil
	})
	select {
	case result := <-done:
		return result.Val.(catalog), true
	case <-ctx.Done():
		return catalog{}, false
	}
}

// Find returns an exact match from the public feed snapshot without fetching the supplied URL.
func (h *Handler) Find(url string) (Listing, string, time.Time, bool) {
	h.mu.Lock()
	cached := h.cache
	h.mu.Unlock()
	for _, feed := range cached.Feeds {
		for _, posting := range feed.Items {
			if posting.URL == url && posting.Description != "" {
				return posting, feed.Name, cached.FetchedAt, true
			}
		}
	}
	return Listing{}, "", time.Time{}, false
}

type compatibility struct {
	Score         int `json:"score"`
	MatchedWeight int `json:"matchedWeight"`
	TotalWeight   int `json:"totalWeight"`
}

type recommendation struct {
	Compatibility *compatibility `json:"compatibility,omitempty"`
	Listing
	MatchedSkills       []string `json:"matchedSkills"`
	ConfirmedSkillCount int      `json:"confirmedSkillCount"`
	MinimumExperience   *int     `json:"minimumExperienceMonths,omitempty"`
	Preview             string   `json:"preview,omitempty"`
	weight              int
}

type sourceResults struct {
	Name     string           `json:"name"`
	Status   string           `json:"status"`
	Listings int              `json:"listings"`
	Jobs     []recommendation `json:"jobs"`
}

func (h *Handler) Discover(w http.ResponseWriter, r *http.Request, owner string) {
	query := r.URL.Query()
	filters := jobFilters{
		Role: strings.TrimSpace(query.Get("role")), Location: strings.TrimSpace(query.Get("location")),
		Company: strings.TrimSpace(query.Get("company")), Skill: strings.TrimSpace(query.Get("skill")),
	}
	if raw := query.Get("years"); raw != "" {
		years, err := strconv.Atoi(raw)
		if err != nil || years < 0 || years > 60 {
			send(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]string{"message": "Enter 0–60 for maximum required years."}})
			return
		}
		maxMonths := years * 12
		filters.MaxMonths = &maxMonths
	}
	if utf8.RuneCountInString(filters.Role) > 100 || utf8.RuneCountInString(filters.Location) > 100 ||
		utf8.RuneCountInString(filters.Company) > 100 || utf8.RuneCountInString(filters.Skill) > 100 {
		send(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]string{
			"code": "invalid_filters", "message": "Use at most 100 characters in each filter.",
		}})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	var raw []byte
	err := h.db.QueryRowContext(ctx, `
		SELECT COALESCE(jsonb_agg(s.canonical_name ORDER BY s.canonical_name), '[]'::jsonb)
		FROM candidate_skills cs JOIN skills s ON cs.skill_id = s.id WHERE cs.user_id = $1`, owner).Scan(&raw)
	cancel()
	var skills []string
	if err != nil || json.Unmarshal(raw, &skills) != nil {
		send(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]string{
			"code": "profile_unavailable", "message": "Could not load the skills from your candidate profile.",
		}})
		return
	}
	manual, manualErr := h.manualListings(r.Context(), owner)
	if manualErr != nil {
		send(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]string{"message": "Could not load your manually saved jobs."}})
		return
	}
	var current catalog
	if len(skills) > 0 {
		var ok bool
		current, ok = h.listings(r.Context())
		if !ok {
			return
		}
	}
	matchers := compileSkills(skills)
	sources := make([]sourceResults, 0, len(current.Feeds))
	for _, feed := range current.Feeds {
		status := "available"
		if feed.Err != nil {
			status = "partial"
			if len(feed.Items) == 0 {
				status = "unavailable"
			}
		}
		sources = append(sources, sourceResults{
			Name: feed.Name, Status: status, Listings: len(feed.Items),
			Jobs: rankJobs(feed.Items, matchers, filters, false),
		})
	}
	if len(manual) > 0 {
		sources = append(sources, sourceResults{Name: "LinkedIn (manual)", Status: "available", Listings: len(manual), Jobs: rankJobs(manual, matchers, filters, true)})
	}
	if scores, err := h.compatibilityScores(r.Context(), owner); err == nil {
		for i := range sources {
			for j := range sources[i].Jobs {
				item := &sources[i].Jobs[j]
				if known, ok := scores[item.URL]; ok {
					item.Compatibility = &known
				}
			}
		}
	}
	result := map[string]any{"needsSkills": len(skills) == 0, "sources": sources}
	if !current.FetchedAt.IsZero() {
		result["fetchedAt"] = current.FetchedAt
	}
	send(w, http.StatusOK, result)
}

type skillMatcher struct {
	name    string
	pattern *regexp.Regexp
}

func compileSkills(skills []string) []skillMatcher {
	result := make([]skillMatcher, 0, len(skills))
	for _, name := range skills {
		if strings.TrimSpace(name) != "" {
			result = append(result, skillMatcher{name, skillmention.Pattern(name)})
		}
	}
	return result
}

type jobFilters struct {
	Role, Location, Company, Skill string
	MaxMonths                      *int
}

func rankJobs(items []Listing, skills []skillMatcher, filters jobFilters, keepUnmatched bool) []recommendation {
	role, location := strings.ToLower(filters.Role), strings.ToLower(filters.Location)
	company := strings.ToLower(filters.Company)
	var skillFilter *regexp.Regexp
	if filters.Skill != "" {
		skillFilter = skillmention.Pattern(filters.Skill)
	}

	result := make([]recommendation, 0)
	seen := make(map[string]bool)
	for _, item := range items {
		if seen[item.URL] || !strings.Contains(strings.ToLower(item.Title), role) ||
			!strings.Contains(strings.ToLower(item.Location), location) ||
			!strings.Contains(strings.ToLower(item.Company), company) {
			continue
		}
		seen[item.URL] = true
		r := recommendation{Listing: item, MatchedSkills: []string{}, ConfirmedSkillCount: len(skills)}
		title := strings.Join(strings.Fields(item.Title), " ")
		description := strings.Join(strings.Fields(item.Description), " ")
		if skillFilter != nil && !skillFilter.MatchString(title) && !skillFilter.MatchString(description) {
			continue
		}
		if requirement := jobexperience.Compare(item.Description, nil).Overall; requirement != nil {
			r.MinimumExperience = &requirement.MinimumMonths
		}
		if filters.MaxMonths != nil && (r.MinimumExperience == nil || *r.MinimumExperience > *filters.MaxMonths) {
			continue
		}
		for _, skill := range skills {
			if skill.pattern.MatchString(title) {
				r.MatchedSkills = append(r.MatchedSkills, skill.name)
				r.weight += 2
			} else if skill.pattern.MatchString(description) {
				r.MatchedSkills = append(r.MatchedSkills, skill.name)
				r.weight++
			}
		}
		if r.weight > 0 || keepUnmatched {
			r.Preview = postingPreview(description)
			result = append(result, r)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.weight != b.weight {
			return a.weight > b.weight
		}
		if a.PublishedAt != nil && b.PublishedAt != nil && !a.PublishedAt.Equal(*b.PublishedAt) {
			return a.PublishedAt.After(*b.PublishedAt)
		}
		if (a.PublishedAt == nil) != (b.PublishedAt == nil) {
			return a.PublishedAt != nil
		}
		return a.URL < b.URL
	})
	return result[:min(len(result), 8)]
}

func postingPreview(text string) string {
	const limit = 420
	for end := range text {
		if end < limit {
			continue
		}
		// The range index is a UTF-8 boundary. Trim to the previous space when possible.
		if space := strings.LastIndexByte(text[:end], ' '); space > limit*3/4 {
			end = space
		}
		return text[:end] + "…"
	}
	return text
}

func send(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (h *Handler) manualListings(ctx context.Context, owner string) ([]Listing, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := h.db.QueryContext(ctx, `
		SELECT id, COALESCE(NULLIF(title,''),left(description,72)), COALESCE(company,''), COALESCE(source_metadata->>'location',''), description, source_url
		FROM jobs WHERE user_id = $1 AND source_metadata->>'provider' = 'LinkedIn (manual)'
		ORDER BY created_at DESC, id DESC LIMIT 100`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Listing
	for rows.Next() {
		var item Listing
		if err := rows.Scan(&item.JobID, &item.Title, &item.Company, &item.Location, &item.Description, &item.URL); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (h *Handler) compatibilityScores(ctx context.Context, owner string) (map[string]compatibility, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := h.db.QueryContext(ctx, `
		SELECT DISTINCT ON (j.source_url) j.source_url, m.score,
			COALESCE((m.explanation->>'matchedWeight')::integer,0), COALESCE((m.explanation->>'totalWeight')::integer,0)
		FROM jobs j JOIN candidate_profiles p ON p.user_id=j.user_id
		JOIN job_matches m ON m.user_id=j.user_id AND m.job_id=j.id
			AND m.job_version=j.version AND m.profile_revision=p.revision
		WHERE j.user_id=$1 AND j.source_url IS NOT NULL AND m.score IS NOT NULL
		ORDER BY j.source_url, m.created_at DESC`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	scores := make(map[string]compatibility)
	for rows.Next() {
		var url string
		var item compatibility
		if err := rows.Scan(&url, &item.Score, &item.MatchedWeight, &item.TotalWeight); err != nil {
			return nil, err
		}
		if item.TotalWeight > 0 {
			scores[url] = item
		}
	}
	return scores, rows.Err()
}
