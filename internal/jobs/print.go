package jobs

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"html/template"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

const printScript = `document.getElementById("print").addEventListener("click", () => window.print());`

var printPage = template.Must(template.New("resume").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · Resume</title>
<style>
  @page { size: A4; margin: 16mm; }
  * { box-sizing: border-box; }
  body { margin: 0; color: #16191f; background: #f3f4f6; font: 14px/1.5 system-ui, sans-serif; }
  header { padding: 1rem; text-align: center; }
  button { padding: .5rem .9rem; background: #4449b5; color: white; border: 0; border-radius: 6px; font: inherit; cursor: pointer; }
  main { max-width: 210mm; margin: 0 auto 2rem; padding: 16mm; background: white; overflow-wrap: anywhere; white-space: pre-wrap; font: 11pt/1.42 system-ui, sans-serif; }
  @media (max-width: 650px) { main { padding: 1.25rem; } }
  @media print { body { background: white; } header { display: none; } main { max-width: none; margin: 0; padding: 0; } }
</style>
</head>
<body><header><button type="button" id="print">Print / Save as PDF</button></header><main>{{.Content}}</main><script>{{.Script}}</script></body>
</html>`))

func (h *Handler) PrintVersion(w http.ResponseWriter, r *http.Request, owner string) {
	var resumeID, versionID pgtype.UUID
	if resumeID.Scan(r.PathValue("id")) != nil || versionID.Scan(r.PathValue("versionId")) != nil {
		fail(w, http.StatusNotFound, "resume_version_not_found", "Resume version not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var title, content string
	err := h.db.QueryRowContext(ctx, `
		SELECT job_title, content FROM resume_versions WHERE user_id = $1 AND resume_id = $2 AND id = $3`,
		owner, resumeID, versionID).Scan(&title, &content)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "resume_version_not_found", "Resume version not found.")
		return
	}
	if err != nil {
		unavailable(w, "print resume version", err)
		return
	}
	hash := sha256.Sum256([]byte(printScript))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; style-src 'unsafe-inline'; script-src 'sha256-"+base64.StdEncoding.EncodeToString(hash[:])+"'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_ = printPage.Execute(w, struct {
		Title, Content string
		Script         template.JS
	}{title, content, template.JS(printScript)})
}
