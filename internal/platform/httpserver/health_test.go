package httpserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type pingFunc func(context.Context) error

func (ping pingFunc) PingContext(ctx context.Context) error {
	return ping(ctx)
}

func TestHealthRoutes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		path       string
		pingErr    error
		wantPing   bool
		wantStatus int
		wantBody   string
	}{
		{"live even without database", "/healthz", errors.New("database down"), false, 200, "{\"status\":\"ok\"}\n"},
		{"database ready", "/readyz", nil, true, 200, "{\"status\":\"ok\"}\n"},
		{"database down", "/readyz", errors.New("database down"), true, 503, "{\"status\":\"unavailable\"}\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pinged := false
			handler := New(pingFunc(func(ctx context.Context) error {
				pinged = true
				if _, ok := ctx.Deadline(); !ok {
					t.Error("database ping has no deadline")
				}
				return tt.pingErr
			}))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if response.Code != tt.wantStatus || response.Body.String() != tt.wantBody {
				t.Errorf("got %d %q, want %d %q", response.Code, response.Body.String(), tt.wantStatus, tt.wantBody)
			}
			if pinged != tt.wantPing {
				t.Errorf("database ping called = %t, want %t", pinged, tt.wantPing)
			}
		})
	}
}
