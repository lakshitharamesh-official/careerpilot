package jobs

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"careerpilot/internal/platform/gemini"
	"github.com/jackc/pgx/v5/pgtype"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type batchFixtureModel struct {
	calls int
}

func (*batchFixtureModel) Model() string { return "fixture-batch" }
func (m *batchFixtureModel) Generate(_ context.Context, _, input string, schema json.RawMessage) (string, error) {
	m.calls++
	if !json.Valid(schema) {
		return "", errors.New("invalid output schema")
	}
	if m.calls == 1 {
		return "", &gemini.HTTPError{Status: 429, RetryAfter: time.Second}
	}
	var payload struct {
		Description string `json:"job_description"`
	}
	if err := json.Unmarshal([]byte(input), &payload); err != nil {
		return "", err
	}
	if strings.Contains(payload.Description, "Docker") {
		return `{"order":[1,0],"requirements":[{"name":"Docker","priority":"required","evidence":"Docker required"}]}`, nil
	}
	return `{"order":[0,1],"requirements":[{"name":"Java","priority":"required","evidence":"Java required"}]}`, nil
}

func TestBatchQueueAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("CAREERPILOT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set CAREERPILOT_TEST_DATABASE_URL to a migrated test database")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	row := func(query string, args ...any) string {
		t.Helper()
		var out string
		if err := db.QueryRowContext(ctx, query, args...).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	owner := row("INSERT INTO users(email,password_hash) VALUES(gen_random_uuid()::text||'@example.invalid','fixture') RETURNING id")
	t.Cleanup(func() { _, _ = db.Exec("DELETE FROM users WHERE id=$1", owner) })
	exec("INSERT INTO candidate_profiles(user_id) VALUES($1)", owner)
	source := row("INSERT INTO profile_sources(user_id,kind) VALUES($1,'resume') RETURNING id", owner)
	content := "Test Candidate\n\nSkills: Java\n\nWork Experience\nUsed Docker."
	resume := row("INSERT INTO resumes(user_id,source_id,storage_key,filename,media_type,extracted_text) VALUES($1,$2::uuid,$2::uuid::text,'test.pdf','application/pdf',$3) RETURNING id", owner, source, content)
	first := row("INSERT INTO jobs(user_id,title,description) VALUES($1,'First','Java required') RETURNING id", owner)
	second := row("INSERT INTO jobs(user_id,title,description) VALUES($1,'Second','Docker required') RETURNING id", owner)
	model := &batchFixtureModel{}
	h := New(db, model)
	batch, err := h.enqueueBatch(ctx, owner, resume, []batchTarget{{id: first}, {id: second}})
	if err != nil {
		t.Fatal(err)
	}
	item, err := h.claimBatchItem(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h.runBatchItem(ctx, item)
	if state := row("SELECT state FROM resume_batch_items WHERE id=$1", item.id); state != "queued" {
		t.Fatal(state)
	}
	if _, err := h.claimBatchItem(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected provider-wide cooldown, got %v", err)
	}
	exec("UPDATE resume_batch_limits SET blocked_until=now()")
	exec("UPDATE resume_batch_items SET available_at=now() WHERE id=$1", item.id)
	for range 2 {
		item, err = h.claimBatchItem(ctx)
		if err != nil {
			t.Fatal(err)
		}
		h.runBatchItem(ctx, item)
	}
	if total := row("SELECT count(*)::text FROM resume_batch_items WHERE user_id=$1 AND batch_id=$2 AND state='completed'", owner, batch); total != "2" {
		t.Fatal(total)
	}
	versionText := row("SELECT content FROM resume_versions WHERE user_id=$1 AND job_id=$2", owner, second)
	if !strings.HasPrefix(versionText, "Test Candidate\n\nWork Experience") || !strings.Contains(versionText, "Skills: Java") {
		t.Fatalf("unexpected factual reorder: %q", versionText)
	}
	var batchItemID, previousVersionID, resumeUUID, jobUUID pgtype.UUID
	if err := db.QueryRowContext(ctx, "SELECT id,version_id FROM resume_batch_items WHERE user_id=$1 AND batch_id=$2 AND job_id=$3",
		owner, batch, second).Scan(&batchItemID, &previousVersionID); err != nil {
		t.Fatal(err)
	}
	if resumeUUID.Scan(resume) != nil || jobUUID.Scan(second) != nil {
		t.Fatal("invalid fixture ID")
	}
	target, err := h.loadResumeJob(ctx, owner, resumeUUID, jobUUID)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := h.saveBatchEdit(ctx, owner, resume, second, batchItemID, previousVersionID, target, versionText+"\nChecked by candidate.")
	if err != nil {
		t.Fatal(err)
	}
	if current := row("SELECT version_id FROM resume_batch_items WHERE id=$1", batchItemID); current != edited.ID {
		t.Fatal("edited version is missing from the batch")
	}
	if _, err := h.saveBatchEdit(ctx, owner, resume, second, batchItemID, previousVersionID, target, "Stale text"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stale edit should be rejected: %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.SetPathValue("id", batch)
	response := httptest.NewRecorder()
	h.DownloadBatchZIP(response, request, owner)
	if response.Code != 200 {
		t.Fatal(response.Body.String())
	}
	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil || len(archive.File) != 2 {
		t.Fatalf("incorrect PDF archive: %v", err)
	}
	for _, file := range archive.File {
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		buffer := make([]byte, 4)
		_, err = r.Read(buffer)
		r.Close()
		if err != nil || string(buffer) != "%PDF" {
			t.Fatalf("not a PDF: %v", err)
		}
	}
	// An expired final attempt must be persisted even if nothing else can be claimed.
	exec(`UPDATE resume_batch_items SET state='running', attempts=3, lease_id=gen_random_uuid(),
		lease_expires_at=now()-interval '1 second' WHERE user_id=$1 AND batch_id=$2`, owner, batch)
	if _, err := h.claimBatchItem(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unexpected claim: %v", err)
	}
	if failed := row("SELECT count(*)::text FROM resume_batch_items WHERE user_id=$1 AND batch_id=$2 AND state='failed'", owner, batch); failed != "2" {
		t.Fatal("expired final attempts were not recorded as failed")
	}

}

func TestBatchRejectsInventedSectionIDs(t *testing.T) {
	original := "Header\n\nSkills\nJava\n\nProjects\nA demo"
	header, sections := splitBatchResume(original)
	if _, err := applySectionOrder(original, header, sections, []int{0, 0}); err == nil {
		t.Fatal("accepted duplicate section")
	}
	if _, err := applySectionOrder(original, header, sections, []int{0, 7}); err == nil {
		t.Fatal("accepted nonexistent section")
	}
}
