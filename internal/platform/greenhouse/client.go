package greenhouse

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"careerpilot/internal/platform/documents"
)

var (
	ErrUnsupportedLink = errors.New("unsupported Greenhouse link")
	ErrNotFound        = errors.New("posting not found")
	ErrUnavailable     = errors.New("Greenhouse unavailable")
	postingPath        = regexp.MustCompile(`^/([a-zA-Z0-9_-]{1,128})/jobs/([1-9][0-9]{0,18})/?$`)
)

type Client struct {
	http *http.Client
}

func New() *Client {
	return &Client{http: &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

type SalaryRange struct {
	MinCents int64  `json:"minCents"`
	MaxCents int64  `json:"maxCents"`
	Currency string `json:"currency"`
	Title    string `json:"title,omitempty"`
}

type Posting struct {
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Company     string        `json:"company,omitempty"`
	Location    string        `json:"location,omitempty"`
	Departments []string      `json:"departments,omitempty"`
	Salary      []SalaryRange `json:"salary,omitempty"`
	SourceURL   string        `json:"sourceUrl"`
	UpdatedAt   *time.Time    `json:"updatedAt,omitempty"`
}

func (c *Client) Fetch(ctx context.Context, link string) (Posting, error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "https" || u.User != nil {
		return Posting{}, ErrUnsupportedLink
	}
	host := strings.ToLower(u.Host)
	if host != "boards.greenhouse.io" && host != "job-boards.greenhouse.io" {
		return Posting{}, ErrUnsupportedLink
	}
	parts := postingPath.FindStringSubmatch(u.EscapedPath())
	if parts == nil {
		return Posting{}, ErrUnsupportedLink
	}

	// The supplied URL is never requested directly.
	endpoint := "https://boards-api.greenhouse.io/v1/boards/" + parts[1] + "/jobs/" + parts[2] + "?pay_transparency=true"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Posting{}, ErrUnavailable
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return Posting{}, ErrUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusGone:
		return Posting{}, ErrNotFound
	case http.StatusOK:
	default:
		return Posting{}, ErrUnavailable
	}
	const maxBody = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return Posting{}, ErrUnavailable
	}
	var raw struct {
		Title       string     `json:"title"`
		Company     string     `json:"company_name"`
		Description string     `json:"content"`
		UpdatedAt   *time.Time `json:"updated_at"`
		Location    struct {
			Name string `json:"name"`
		} `json:"location"`
		Departments []struct {
			Name string `json:"name"`
		} `json:"departments"`
		Salary []struct {
			Min      *int64 `json:"min_cents"`
			Max      *int64 `json:"max_cents"`
			Currency string `json:"currency_type"`
			Title    string `json:"title"`
		} `json:"pay_input_ranges"`
	}
	if json.Unmarshal(body, &raw) != nil {
		return Posting{}, ErrUnavailable
	}
	posting := Posting{
		Title: clean(raw.Title), Company: clean(raw.Company),
		Description: documents.HTMLText(raw.Description), Location: clean(raw.Location.Name),
		SourceURL: "https://" + host + "/" + parts[1] + "/jobs/" + parts[2], UpdatedAt: raw.UpdatedAt,
	}
	if posting.Title == "" || posting.Description == "" {
		return Posting{}, ErrUnavailable
	}
	for _, department := range raw.Departments {
		if name := clean(department.Name); name != "" {
			posting.Departments = append(posting.Departments, name)
		}
	}
	for _, salary := range raw.Salary {
		if salary.Min != nil && salary.Max != nil && *salary.Min >= 0 && *salary.Max >= *salary.Min &&
			len(salary.Currency) == 3 && strings.IndexFunc(salary.Currency, func(r rune) bool { return r < 'A' || r > 'Z' }) == -1 {
			posting.Salary = append(posting.Salary, SalaryRange{*salary.Min, *salary.Max, salary.Currency, clean(salary.Title)})
		}
	}
	return posting, nil
}

func clean(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\x00", ""))
}
