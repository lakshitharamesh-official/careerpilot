package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const defaultModel = "gemini-3.8-flash"

var modelName = regexp.MustCompile(`^gemini-[a-z0-9][a-z0-9.-]*$`)

var (
	ErrNotConfigured = errors.New("Gemini API key not configured")
	ErrTimeout       = errors.New("Gemini request timed out")
)

type HTTPError struct {
	Status     int
	RetryAfter time.Duration
}

func (e *HTTPError) Error() string { return fmt.Sprintf("Gemini returned HTTP %d", e.Status) }

func retryDelay(value string) time.Duration {
	if seconds, err := strconv.Atoi(value); err == nil {
		return time.Duration(min(max(seconds, 0), 86400)) * time.Second
	}
	if deadline, err := http.ParseTime(value); err == nil {
		return min(max(time.Until(deadline), 0), 24*time.Hour)
	}
	return 0
}

type Client struct {
	key   string
	model string
	http  *http.Client
}

func New(key, model string) (*Client, error) {
	if model == "" {
		model = defaultModel
	}
	if !modelName.MatchString(model) {
		return nil, errors.New("GEMINI_MODEL must be a Gemini model ID")
	}
	return &Client{
		key:   strings.TrimSpace(key),
		model: model,
		http: &http.Client{
			Timeout: 60 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *Client) Model() string {
	return c.model
}

func (c *Client) Generate(ctx context.Context, instruction, input string, schema json.RawMessage) (string, error) {
	if c.key == "" {
		return "", ErrNotConfigured
	}
	config := map[string]any{
		"responseMimeType": "application/json", "responseJsonSchema": schema,
		"maxOutputTokens": 8192,
	}
	if c.model == defaultModel {
		config["thinkingConfig"] = map[string]string{"thinkingLevel": "LOW"}
	}
	body, err := json.Marshal(map[string]any{
		"systemInstruction": map[string]any{"parts": []map[string]string{{"text": instruction}}},
		"contents":          []map[string]any{{"role": "user", "parts": []map[string]string{{"text": input}}}},
		"generationConfig":  config,
	})
	if err != nil {
		return "", err
	}
	endpoint := "https://generativelanguage.googleapis.com/v1beta/models/" + c.model + ":generateContent"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.key)
	var connected, sent atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn:      func(httptrace.GotConnInfo) { connected.Store(true) },
		WroteRequest: func(info httptrace.WroteRequestInfo) { sent.Store(info.Err == nil) },
	}))
	started := time.Now()
	response, err := c.http.Do(req)
	if err != nil {
		reason := "transport_error"
		var timeout interface{ Timeout() bool }
		switch {
		case errors.Is(err, context.Canceled):
			reason = "canceled"
		case errors.As(err, &timeout) && timeout.Timeout():
			reason = "timeout"
			err = ErrTimeout
		}
		phase := "connecting"
		if sent.Load() {
			phase = "waiting_for_response_headers"
		} else if connected.Load() {
			phase = "sending_request"
		}
		slog.Warn("Gemini request failed", "model", c.model, "reason", reason, "phase", phase, "elapsed_ms", time.Since(started).Milliseconds())
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		slog.Warn("Gemini request failed", "model", c.model, "http_status", response.StatusCode, "elapsed_ms", time.Since(started).Milliseconds())
		return "", &HTTPError{Status: response.StatusCode, RetryAfter: retryDelay(response.Header.Get("Retry-After"))}
	}
	const maxResponse = 256 << 10
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	var timeout interface{ Timeout() bool }
	if errors.As(err, &timeout) && timeout.Timeout() {
		slog.Warn("Gemini request failed", "model", c.model, "reason", "timeout", "phase", "reading_response", "elapsed_ms", time.Since(started).Milliseconds())
		return "", ErrTimeout
	}
	if err != nil || len(data) > maxResponse {
		slog.Warn("Gemini response rejected", "model", c.model, "reason", "response_unreadable_or_too_large")
		return "", errors.New("could not read Gemini response")
	}
	var result struct {
		Candidates []struct {
			FinishReason string `json:"finishReason"`
			Content      struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if json.Unmarshal(data, &result) != nil || len(result.Candidates) != 1 {
		slog.Warn("Gemini response rejected", "model", c.model, "reason", "missing_or_invalid_candidate")
		return "", errors.New("Gemini did not return a complete result")
	}
	if reason := result.Candidates[0].FinishReason; reason != "STOP" {
		switch reason {
		case "MAX_TOKENS", "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "OTHER":
		default:
			reason = "unknown"
		}
		slog.Warn("Gemini response rejected", "model", c.model, "finish_reason", reason)
		return "", errors.New("Gemini did not return a complete result")
	}
	var output strings.Builder
	for _, part := range result.Candidates[0].Content.Parts {
		if !part.Thought {
			output.WriteString(part.Text)
		}
	}
	if output.Len() == 0 {
		slog.Warn("Gemini response rejected", "model", c.model, "reason", "empty_output")
		return "", errors.New("Gemini returned an empty result")
	}
	return output.String(), nil
}
