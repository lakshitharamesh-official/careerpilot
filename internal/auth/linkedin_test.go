package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"careerpilot/internal/platform/linkedin"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type linkedInFixture struct{ identity linkedin.Identity }

func (*linkedInFixture) Origin() string { return "http://localhost:5173" }

func (*linkedInFixture) AuthURL(state, nonce, verifier string) string {
	return "https://www.linkedin.com/oauth/v2/authorization?" + url.Values{"state": {state}, "nonce": {nonce}, "verifier": {verifier}}.Encode()
}

func (f *linkedInFixture) Exchange(_ context.Context, _, _, _ string) (linkedin.Identity, error) {
	return f.identity, nil
}

func TestLinkedInFlowAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("CAREERPILOT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set CAREERPILOT_TEST_DATABASE_URL to a migrated test database")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	h, err := New(db, "")
	if err != nil {
		t.Fatal(err)
	}
	fixture := &linkedInFixture{identity: linkedin.Identity{Subject: "integration-" + oauthStateForTest(t, db), EmailVerified: true}}
	fixture.identity.Email = fixture.identity.Subject + "@example.invalid"
	t.Cleanup(func() { _, _ = db.Exec("DELETE FROM users WHERE email = $1", fixture.identity.Email) })
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	h.RegisterLinkedIn(mux, fixture)
	start := httptest.NewRecorder()
	mux.ServeHTTP(start, httptest.NewRequest(http.MethodPost, "http://localhost:5173/api/v1/auth/linkedin/start", nil))
	var reply struct{ URL string }
	if start.Code != 200 || json.Unmarshal(start.Body.Bytes(), &reply) != nil {
		t.Fatal(start.Code, start.Body.String())
	}
	destination, err := url.Parse(reply.URL)
	if err != nil {
		t.Fatal(err)
	}
	state := destination.Query().Get("state")
	callback := func(cookie bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "http://localhost:5173/api/v1/auth/linkedin/callback?code=fixture&state="+url.QueryEscape(state), nil)
		if cookie {
			r.AddCookie(start.Result().Cookies()[0])
		}
		mux.ServeHTTP(w, r)
		return w
	}
	if got := callback(false).Header().Get("Location"); got != "http://localhost:5173/?linkedin=invalid_flow#overview" {
		t.Fatal(got)
	}
	signedIn := callback(true)
	if got := signedIn.Header().Get("Location"); got != "http://localhost:5173/?linkedin=signed_in#overview" {
		t.Fatal(got)
	}
	if got := callback(true).Header().Get("Location"); got != "http://localhost:5173/?linkedin=invalid_flow#overview" {
		t.Fatal(got)
	}
	var session *http.Cookie
	for _, item := range signedIn.Result().Cookies() {
		if item.Name == cookieName {
			session = item
		}
	}
	if session == nil {
		t.Fatal("missing session cookie")
	}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodDelete, "http://localhost:5173/api/v1/profile/linkedin", nil)
	request.AddCookie(session)
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatal("disconnect should preserve the only sign-in method", response.Code)
	}
	password := httptest.NewRequest(http.MethodPost, "http://localhost:5173/api/v1/profile/linkedin/password",
		strings.NewReader(`{"password":"fixture-only-password"}`))
	password.AddCookie(session)
	withPassword := httptest.NewRecorder()
	mux.ServeHTTP(withPassword, password)
	if withPassword.Code != http.StatusNoContent {
		t.Fatal(withPassword.Code, withPassword.Body.String())
	}
	disconnect := httptest.NewRecorder()
	mux.ServeHTTP(disconnect, request)
	if disconnect.Code != http.StatusNoContent {
		t.Fatal(disconnect.Code, disconnect.Body.String())
	}
	var connected bool
	if err := db.QueryRow("SELECT EXISTS(SELECT FROM linkedin_accounts WHERE subject=$1)", fixture.identity.Subject).Scan(&connected); err != nil || connected {
		t.Fatalf("provider still linked: %v, %v", connected, err)
	}
}

func oauthStateForTest(t *testing.T, db *sql.DB) string {
	t.Helper()
	var id string
	if err := db.QueryRow("SELECT gen_random_uuid()::text").Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
