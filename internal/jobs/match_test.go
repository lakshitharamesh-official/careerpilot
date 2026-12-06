package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const jobText = "Required: Go and Docker. Preferred: PostgreSQL."

const modelResult = `{"requirements":[
	{"name":"Go","priority":"required","evidence":"Required: Go and Docker."},
	{"name":"Docker","priority":"required","evidence":"Required: Go and Docker."},
	{"name":"PostgreSQL","priority":"preferred","evidence":"Preferred: PostgreSQL."},
	{"name":"Docker","priority":"required","evidence":"Required: Go and Docker."},
	{"name":"Python","priority":"required","evidence":"Python required"}
]}`

func TestSkillScore(t *testing.T) {
	requirements, err := validateRequirements(modelResult, jobText)
	if err != nil || len(requirements) != 3 {
		t.Fatalf("unexpected validated requirements: %v (%v)", requirements, err)
	}
	result := score(requirements, []string{"go", " PostgreSQL "}, 7, "test")
	if result.Score == nil || *result.Score != 60 || result.MatchedWeight != 3 ||
		result.TotalWeight != 5 || len(result.Missing) != 1 || result.Missing[0].Name != "Docker" {
		t.Fatalf("unexpected score: %+v", result)
	}
	if score(nil, []string{"Go"}, 1, "test").Score != nil {
		t.Fatal("scored a job with no requirements")
	}
}

type fixtureModel struct{ calls int }

func (*fixtureModel) Model() string { return "fixture-model" }
func (m *fixtureModel) Generate(_ context.Context, _, _ string, _ json.RawMessage) (string, error) {
	m.calls++
	return modelResult, nil
}

func TestMatchAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("CAREERPILOT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set CAREERPILOT_TEST_DATABASE_URL to a migrated test database")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	row := func(query string, args ...any) string {
		t.Helper()
		var value string
		if err := db.QueryRow(query, args...).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	newUser := func() string {
		id := row("INSERT INTO users (email, password_hash) VALUES (gen_random_uuid()::text || '@example.invalid', 'fixture') RETURNING id")
		t.Cleanup(func() {
			if _, err := db.Exec("DELETE FROM users WHERE id = $1", id); err != nil {
				t.Error(err)
			}
		})
		exec("INSERT INTO candidate_profiles (user_id) VALUES ($1)", id)
		return id
	}
	owner, other := newUser(), newUser()
	model := &fixtureModel{}
	h := New(db, model)
	call := func(handler func(http.ResponseWriter, *http.Request, string), owner, id, body string, status int) []byte {
		t.Helper()
		resp := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		req.SetPathValue("id", id)
		handler(resp, req, owner)
		if resp.Code != status {
			t.Fatalf("wanted %d, got %d: %s", status, resp.Code, resp.Body)
		}
		return resp.Body.Bytes()
	}
	var job job
	if err := json.Unmarshal(call(h.Create, owner, "", `{"title":"Engineer","description":"`+jobText+`"}`, 201), &job); err != nil {
		t.Fatal(err)
	}
	call(h.Match, other, job.ID, "", 404)
	call(h.Match, owner, job.ID, "", 422)
	source := row("INSERT INTO profile_sources (user_id, kind) VALUES ($1, 'manual') RETURNING id", owner)
	addSkill := func(name string) {
		exec("INSERT INTO skills (canonical_name) VALUES ($1) ON CONFLICT DO NOTHING", name)
		exec("INSERT INTO candidate_skills (user_id, source_id, skill_id, evidence) SELECT $1, $2, id, $3 FROM skills WHERE canonical_name = $3", owner, source, name)
	}
	addSkill("Go")
	readMatch := func(status, score int) {
		t.Helper()
		var m matchResult
		if err := json.Unmarshal(call(h.Match, owner, job.ID, "", status), &m); err != nil || m.Score == nil || *m.Score != score {
			t.Fatalf("unexpected persisted match, wanted %d: %+v (%v)", score, m, err)
		}
	}
	readMatch(201, 40)
	readMatch(200, 40)
	addSkill("PostgreSQL")
	exec("UPDATE candidate_profiles SET revision = revision + 1 WHERE user_id = $1", owner)
	readMatch(201, 60)
	if model.calls != 1 {
		t.Fatalf("wanted one model call, got %d", model.calls)
	}
	if count := row("SELECT count(*)::text FROM job_skills WHERE user_id = $1 AND job_id = $2", owner, job.ID); count != "3" {
		t.Fatalf("expected three stored requirements, got %s", count)
	}
}
