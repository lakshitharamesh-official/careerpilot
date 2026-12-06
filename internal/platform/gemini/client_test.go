package gemini

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestStructuredRequest(t *testing.T) {
	client, err := New("test-key", "gemini-test")
	if err != nil {
		t.Fatal(err)
	}
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost ||
			request.URL.String() != "https://generativelanguage.googleapis.com/v1beta/models/gemini-test:generateContent" ||
			request.Header.Get("x-goog-api-key") != "test-key" {
			t.Fatal("unexpected Gemini request")
		}
		var body struct {
			Config struct {
				MIME   string          `json:"responseMimeType"`
				Schema json.RawMessage `json:"responseJsonSchema"`
			} `json:"generationConfig"`
			Contents []struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"contents"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Config.MIME != "application/json" || string(body.Config.Schema) != `{"type":"object"}` ||
			len(body.Contents) != 1 || len(body.Contents[0].Parts) != 1 || body.Contents[0].Parts[0].Text != "resume text" {
			t.Fatal("missing structured output config or resume text")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
			`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"thought":true,"text":"ignored"},{"text":"{}"}]}}]}`,
		))}, nil
	})
	output, err := client.Generate(context.Background(), "instructions", "resume text", json.RawMessage(`{"type":"object"}`))
	if err != nil || output != "{}" {
		t.Fatalf("got %q, error %v", output, err)
	}
}
