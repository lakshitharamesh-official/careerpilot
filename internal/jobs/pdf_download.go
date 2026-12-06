package jobs

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
)

var fileSeparators = regexp.MustCompile(`[^a-zA-Z0-9]+`)

func pdfName(title string) string {
	slug := strings.Trim(fileSeparators.ReplaceAllString(title, "-"), "-")
	if slug == "" {
		slug = "tailored"
	}
	return slug[:min(len(slug), 70)] + "-resume.pdf"
}

func resumePDF(title, text string) ([]byte, error) {
	font, err := sfnt.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}
	var buffer sfnt.Buffer
	for _, r := range text {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		glyph, err := font.GlyphIndex(&buffer, r)
		if err != nil || glyph == 0 {
			return nil, errors.New("unsupported PDF font character")
		}
	}
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(16, 16, 16)
	pdf.SetAutoPageBreak(true, 16)
	pdf.SetTitle(title, true)
	pdf.AddUTF8FontFromBytes("Resume", "", goregular.TTF)
	pdf.AddPage()
	pdf.SetFont("Resume", "", 11)
	pdf.MultiCell(0, 5, strings.ReplaceAll(strings.ReplaceAll(text, "\r", ""), "\t", "    "), "", "L", false)
	var output bytes.Buffer
	if err := pdf.Output(&output); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func (h *Handler) DownloadVersionPDF(w http.ResponseWriter, r *http.Request, owner string) {
	var resumeID, versionID pgtype.UUID
	if resumeID.Scan(r.PathValue("id")) != nil || versionID.Scan(r.PathValue("versionId")) != nil {
		fail(w, http.StatusNotFound, "resume_version_not_found", "Resume version not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var title, text string
	err := h.db.QueryRowContext(ctx, `SELECT job_title,content FROM resume_versions WHERE user_id=$1 AND resume_id=$2 AND id=$3`,
		owner, resumeID, versionID).Scan(&title, &text)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "resume_version_not_found", "Resume version not found.")
	case err != nil:
		unavailable(w, "download resume PDF", err)
	default:
		body, err := resumePDF(title, text)
		if err != nil {
			fail(w, http.StatusUnprocessableEntity, "pdf_font", "This text needs a font outside the download template. Use Print / Save PDF from the resume preview.")
			return
		}
		download(w, "application/pdf", pdfName(title), body)
	}
}

func (h *Handler) DownloadBatchZIP(w http.ResponseWriter, r *http.Request, owner string) {
	var id pgtype.UUID
	if id.Scan(r.PathValue("id")) != nil {
		fail(w, http.StatusNotFound, "batch_not_found", "Resume batch not found.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var exists bool
	if err := h.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM resume_batches WHERE user_id=$1 AND id=$2)", owner, id).Scan(&exists); err != nil {
		unavailable(w, "load resume batch", err)
		return
	}
	if !exists {
		fail(w, http.StatusNotFound, "batch_not_found", "Resume batch not found.")
		return
	}
	rows, err := h.db.QueryContext(ctx, `
		SELECT v.job_title,v.content FROM resume_batch_items i JOIN resume_versions v ON i.user_id=v.user_id AND i.version_id=v.id
		WHERE i.user_id=$1 AND i.batch_id=$2 AND i.state='completed' ORDER BY i.id`, owner, id)
	if err != nil {
		unavailable(w, "load completed resumes", err)
		return
	}
	defer rows.Close()
	var result bytes.Buffer
	archive := zip.NewWriter(&result)
	count := 0
	for rows.Next() {
		var title, text string
		if err := rows.Scan(&title, &text); err != nil {
			unavailable(w, "load completed resume", err)
			return
		}
		pdf, err := resumePDF(title, text)
		if err != nil {
			fail(w, http.StatusUnprocessableEntity, "pdf_font", "A resume contains text outside the download template. Open that version and use Print / Save PDF.")
			return
		}
		count++
		entry, err := archive.Create(fmt.Sprintf("%02d-%s", count, pdfName(title)))
		if err != nil {
			unavailable(w, "create PDF archive", err)
			return
		}
		if _, err := entry.Write(pdf); err != nil {
			unavailable(w, "write PDF archive", err)
			return
		}
	}
	if err := rows.Err(); err != nil {
		unavailable(w, "read completed resumes", err)
		return
	}
	if count == 0 {
		fail(w, http.StatusConflict, "no_completed_resumes", "Wait for at least one resume to complete before downloading.")
		return
	}
	if err := archive.Close(); err != nil {
		unavailable(w, "finish PDF archive", err)
		return
	}
	download(w, "application/zip", "careerpilot-tailored-resumes.zip", result.Bytes())
}

func download(w http.ResponseWriter, contentType, filename string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
