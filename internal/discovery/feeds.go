package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"careerpilot/internal/platform/documents"
)

type Listing struct {
	JobID       string     `json:"jobId,omitempty"`
	Title       string     `json:"title"`
	Company     string     `json:"company"`
	Location    string     `json:"location,omitempty"`
	URL         string     `json:"url"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	Description string     `json:"-"`
}

type feed struct {
	Name  string
	Items []Listing
	Err   error
}

const greenhouseSource = "Greenhouse"
const himalayasSource = "Himalayas"
const jobicySource = "Jobicy"

func loadFeeds(ctx context.Context, client *http.Client) []feed {
	feeds := []struct {
		name string
		load func(context.Context, *http.Client) ([]Listing, error)
	}{
		{greenhouseSource, loadGreenhouse},
		{himalayasSource, loadHimalayas},
		{jobicySource, loadJobicy},
	}
	result := make([]feed, len(feeds))
	var wg sync.WaitGroup
	for i, source := range feeds {
		wg.Go(func() {
			items, err := source.load(ctx, client)
			result[i] = feed{Name: source.name, Items: items, Err: err}
		})
	}
	wg.Wait()
	return result
}

func fetchJSON(ctx context.Context, client *http.Client, endpoint string, value any) error {
	const maxBody = 12 << 20
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("provider HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(body) > maxBody {
		return fmt.Errorf("provider response exceeds size limit")
	}
	return json.Unmarshal(body, value)
}

func loadGreenhouse(ctx context.Context, client *http.Client) ([]Listing, error) {
	// These employer boards publish roles in India as well as other regions.
	boards := []struct{ slug, company string }{{"rubrik", "Rubrik"}, {"mongodb", "MongoDB"}}
	var jobs []Listing
	var firstError error
	for _, board := range boards {
		var result struct {
			Jobs []struct {
				ID          int64                 `json:"id"`
				InternalID  *int64                `json:"internal_job_id"`
				Title       string                `json:"title"`
				Content     string                `json:"content"`
				PublishedAt *time.Time            `json:"first_published"`
				Location    struct{ Name string } `json:"location"`
			} `json:"jobs"`
		}
		err := fetchJSON(ctx, client, "https://boards-api.greenhouse.io/v1/boards/"+board.slug+"/jobs?content=true", &result)
		if err != nil {
			if firstError == nil {
				firstError = err
			}
			continue
		}
		for _, item := range result.Jobs {
			if item.ID <= 0 || item.InternalID == nil || item.Title == "" {
				continue
			}
			jobs = append(jobs, Listing{
				Title: item.Title, Company: board.company, Location: strings.TrimSpace(item.Location.Name),
				URL:         "https://job-boards.greenhouse.io/" + board.slug + "/jobs/" + strconv.FormatInt(item.ID, 10),
				Description: documents.HTMLText(item.Content), PublishedAt: item.PublishedAt,
			})
		}
	}
	return jobs, firstError
}

func loadHimalayas(ctx context.Context, client *http.Client) ([]Listing, error) {
	var jobs []Listing
	for _, offset := range []int{0, 20, 40} {
		var result struct {
			Jobs []struct {
				Title       string   `json:"title"`
				Company     string   `json:"companyName"`
				Location    []string `json:"locationRestrictions"`
				Description string   `json:"description"`
				URL         string   `json:"applicationLink"`
				PublishedAt int64    `json:"pubDate"`
				ExpiresAt   int64    `json:"expiryDate"`
			} `json:"jobs"`
		}
		endpoint := "https://himalayas.app/jobs/api?limit=20&offset=" + strconv.Itoa(offset)
		if err := fetchJSON(ctx, client, endpoint, &result); err != nil {
			return jobs, err
		}
		for _, item := range result.Jobs {
			if item.Title == "" || !providerLink(item.URL, "himalayas.app") || item.ExpiresAt > 0 && item.ExpiresAt <= time.Now().Unix() {
				continue
			}
			location := "Remote"
			if len(item.Location) > 0 {
				location += " · " + strings.Join(item.Location, ", ")
			}
			jobs = append(jobs, Listing{
				Title: item.Title, Company: item.Company, Location: location, URL: item.URL,
				Description: documents.HTMLText(item.Description), PublishedAt: unixDate(item.PublishedAt),
			})
		}
		if len(result.Jobs) < 20 {
			break
		}
	}
	return jobs, nil
}

func loadJobicy(ctx context.Context, client *http.Client) ([]Listing, error) {
	var result struct {
		Success bool `json:"success"`
		Jobs    []struct {
			Title       string `json:"jobTitle"`
			Company     string `json:"companyName"`
			Location    string `json:"jobGeo"`
			Description string `json:"jobDescription"`
			URL         string `json:"url"`
			PublishedAt string `json:"pubDate"`
			ExpiresAt   string `json:"expiryDate"`
		} `json:"jobs"`
	}
	if err := fetchJSON(ctx, client, "https://jobicy.com/api/jobs?count=50", &result); err != nil {
		return nil, err
	}
	if !result.Success {
		return nil, fmt.Errorf("provider did not return a successful feed")
	}
	jobs := make([]Listing, 0, len(result.Jobs))
	for _, item := range result.Jobs {
		expires := providerDate(item.ExpiresAt)
		if item.Title == "" || !providerLink(item.URL, "jobicy.com") || expires != nil && !expires.After(time.Now()) {
			continue
		}
		location := "Remote"
		if item.Location != "" {
			location += " · " + item.Location
		}
		jobs = append(jobs, Listing{
			Title: item.Title, Company: item.Company, Location: location, URL: item.URL,
			Description: documents.HTMLText(item.Description), PublishedAt: providerDate(item.PublishedAt),
		})
	}
	return jobs, nil
}

func providerLink(raw, host string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Host == host
}

func unixDate(value int64) *time.Time {
	if value <= 0 {
		return nil
	}
	t := time.Unix(value, 0).UTC()
	return &t
}

func providerDate(value string) *time.Time {
	for _, layout := range []string{time.RFC3339, time.DateTime} {
		if t, err := time.Parse(layout, value); err == nil {
			return &t
		}
	}
	return nil
}
