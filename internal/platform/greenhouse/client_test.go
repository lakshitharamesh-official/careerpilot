package greenhouse

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFetchUsesFixedAPIAndConvertsDescription(t *testing.T) {
	client := New()
	client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		if got := r.URL.String(); got != "https://boards-api.greenhouse.io/v1/boards/example/jobs/123?pay_transparency=true" {
			t.Fatalf("unexpected upstream URL %s", got)
		}
		return &http.Response{
			StatusCode: 200,
			Body: io.NopCloser(strings.NewReader(`{
				"title":"Developer","company_name":"Example","location":{"name":"Bengaluru"},
				"departments":[{"name":"Engineering"}],
				"content":"&lt;h2&gt;Requirements&lt;/h2&gt;&lt;ul&gt;&lt;li&gt;Go &amp;amp; SQL&lt;/li&gt;&lt;/ul&gt;&lt;script&gt;hidden&lt;/script&gt;",
				"pay_input_ranges":[{"min_cents":10000,"max_cents":20000,"currency_type":"INR"}]
			}`)),
		}, nil
	})
	job, err := client.Fetch(context.Background(), "https://job-boards.greenhouse.io/example/jobs/123?utm_source=example")
	if err != nil {
		t.Fatal(err)
	}
	if job.SourceURL != "https://job-boards.greenhouse.io/example/jobs/123" ||
		job.Description != "Requirements\n• Go & SQL" || job.Company != "Example" ||
		job.Location != "Bengaluru" || len(job.Departments) != 1 || len(job.Salary) != 1 {
		t.Fatalf("unexpected posting: %+v", job)
	}
}

func TestRejectsUnsupportedLinksBeforeNetworking(t *testing.T) {
	client := New()
	client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unexpected request to %s", r.URL)
		return nil, nil
	})
	for _, link := range []string{
		"https://job-boards.greenhouse.io.example.com/example/jobs/123",
		"https://job-boards.greenhouse.io:443/example/jobs/123",
		"http://boards.greenhouse.io/example/jobs/123",
		"https://user@boards.greenhouse.io/example/jobs/123",
		"https://boards.greenhouse.io/example%2fother/jobs/123",
		"https://boards.greenhouse.io/example",
	} {
		if _, err := client.Fetch(context.Background(), link); !errors.Is(err, ErrUnsupportedLink) {
			t.Errorf("expected rejection for %s, got %v", link, err)
		}
	}
}
