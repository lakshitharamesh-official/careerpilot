package profile

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"careerpilot/internal/platform/gemini"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const sourceText = "Skills: Go\nBackend Engineer at Example Co\nExample University — BS\nLedger: reconciles payments"
const providerResult = `{"facts":[
	{"kind":"skill","name":"Go","detail":"","evidence":"Skills: Go"},
	{"kind":"experience","name":"Backend Engineer","detail":"Example Co","evidence":"Backend Engineer at Example Co"},
	{"kind":"education","name":"Example University","detail":"BS","evidence":"Example University — BS"},
	{"kind":"project","name":"Ledger","detail":"reconciles payments","evidence":"Ledger: reconciles payments"},
	{"kind":"skill","name":"Rust","detail":"","evidence":"Skills: Go"},
	{"kind":"skill","name":"Kubernetes","detail":"","evidence":"Kubernetes"}
]}`

func TestValidateFacts(t *testing.T) {
	facts, err := validateFacts(providerResult, sourceText)
	if err != nil || len(facts) != 4 {
		t.Fatalf("expected four grounded facts, got %v, error %v", facts, err)
	}
	if _, err := validateFacts(providerResult+"{}", sourceText); err == nil {
		t.Fatal("accepted trailing JSON")
	}
}

type testModel struct {
	calls int
}

func (*testModel) Model() string { return "test" }

func (m *testModel) Generate(_ context.Context, _, _ string, _ json.RawMessage) (string, error) {
	m.calls++
	return providerResult, nil
}

func TestReviewAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("CAREERPILOT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set CAREERPILOT_TEST_DATABASE_URL to a migrated test database")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	newUser := func() string {
		t.Helper()
		var id string
		err := db.QueryRow(`
			INSERT INTO users (email, password_hash)
			VALUES (gen_random_uuid()::text || '@example.invalid', 'fixture') RETURNING id`).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec("DELETE FROM users WHERE id = $1", id); err != nil {
				t.Error(err)
			}
		})
		if _, err := db.Exec("INSERT INTO candidate_profiles (user_id) VALUES ($1)", id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// Cleanup must run before closing the connection pool.
	db.SetMaxOpenConns(2)
	owner, other := newUser(), newUser()
	var id string
	err = db.QueryRow(`
		WITH source AS (
			INSERT INTO profile_sources (user_id, kind) VALUES ($1, 'resume') RETURNING id, user_id
		)
		INSERT INTO resumes (user_id, source_id, storage_key, filename, media_type, extracted_text)
		SELECT user_id, id, id::text, 'fixture.pdf', 'application/pdf', $2 FROM source RETURNING id`,
		owner, sourceText).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}

	model := &testModel{}
	h := New(db, model)
	call := func(handler func(http.ResponseWriter, *http.Request, string), owner, body string, status int) []byte {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		request.SetPathValue("id", id)
		response := httptest.NewRecorder()
		handler(response, request, owner)
		if response.Code != status {
			t.Fatalf("expected status %d, got %d: %s", status, response.Code, response.Body)
		}
		return response.Body.Bytes()
	}
	disabled, err := gemini.New("", "")
	if err != nil {
		t.Fatal(err)
	}
	call(New(db, disabled).Extract, owner, "", http.StatusServiceUnavailable)
	call(h.Extract, other, "", http.StatusNotFound)
	var d draft
	if err := json.Unmarshal(call(h.Extract, owner, "", http.StatusOK), &d); err != nil || len(d.Facts) != 4 {
		t.Fatalf("bad draft: %v, %v", d, err)
	}
	call(h.Extract, owner, "", http.StatusOK)
	if model.calls != 1 {
		t.Fatalf("expected one provider call, got %d", model.calls)
	}
	profile := func(owner string) []fact {
		t.Helper()
		var response struct {
			Facts []fact
		}
		if err := json.Unmarshal(call(h.Get, owner, "", http.StatusOK), &response); err != nil {
			t.Fatal(err)
		}
		return response.Facts
	}
	if len(profile(owner)) != 0 {
		t.Fatal("unreviewed facts were written to the profile")
	}
	call(h.Confirm, owner, `{"draftId":"`+d.ID+`","selected":[0,8]}`, http.StatusUnprocessableEntity)
	if len(profile(owner)) != 0 {
		t.Fatal("invalid review partially updated the profile")
	}
	body := `{"draftId":"` + d.ID + `","selected":[0,1,2]}`
	call(h.Confirm, other, body, http.StatusNotFound)
	call(h.Confirm, owner, body, http.StatusOK)
	call(h.Confirm, owner, body, http.StatusConflict)
	if len(profile(owner)) != 3 || len(profile(other)) != 0 {
		t.Fatal("confirmation saved the wrong facts")
	}
}
