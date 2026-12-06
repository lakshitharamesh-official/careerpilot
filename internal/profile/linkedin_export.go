package profile

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

const maxLinkedInUpload = 5 << 20
const maxLinkedInCSV = 1 << 20

type exportTable struct {
	file    string
	kind    string
	names   []string
	details []string
}

var exportTables = []exportTable{
	{"skills.csv", "skill", []string{"name", "skill"}, nil},
	{"positions.csv", "experience", []string{"title"}, []string{"company name", "company"}},
	{"education.csv", "education", []string{"school name", "school"}, []string{"degree name", "degree"}},
	{"projects.csv", "project", []string{"title", "name", "project name"}, []string{"description"}},
}

func (h *Handler) ImportLinkedIn(w http.ResponseWriter, r *http.Request, owner string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLinkedInUpload+(64<<10))
	form, err := r.MultipartReader()
	if err != nil {
		fail(w, http.StatusBadRequest, "invalid_export", "Upload a LinkedIn ZIP archive or supported CSV export.")
		return
	}
	part, err := form.NextPart()
	if err != nil || part.FormName() != "file" || part.FileName() == "" {
		fail(w, http.StatusBadRequest, "invalid_export", "Select one LinkedIn export file.")
		return
	}
	content, err := io.ReadAll(io.LimitReader(part, maxLinkedInUpload+1))
	if err != nil || len(content) > maxLinkedInUpload {
		fail(w, http.StatusRequestEntityTooLarge, "export_too_large", "Use an export up to 5 MiB.")
		return
	}
	if _, err = form.NextPart(); !errors.Is(err, io.EOF) {
		fail(w, http.StatusBadRequest, "invalid_export", "Select one LinkedIn export file.")
		return
	}
	facts, err := parseLinkedInExport(part.FileName(), content)
	if err != nil || len(facts) == 0 {
		fail(w, http.StatusUnprocessableEntity, "invalid_export", "No supported facts found. Use Skills.csv, Positions.csv, Education.csv, Projects.csv, or a ZIP containing those files.")
		return
	}
	rawID := make([]byte, 16)
	if _, err = rand.Read(rawID); err != nil {
		unavailable(w)
		return
	}
	result := draft{ID: hex.EncodeToString(rawID), Model: "linkedin-export", PromptVersion: "csv-v1", Facts: facts}
	raw, err := json.Marshal(result)
	if err != nil {
		unavailable(w)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var sourceID string
	err = h.db.QueryRowContext(ctx, `
		INSERT INTO profile_sources (user_id, kind, draft) VALUES ($1, 'linkedin', $2::jsonb) RETURNING id`,
		owner, raw).Scan(&sourceID)
	if err != nil {
		unavailable(w)
		return
	}
	send(w, http.StatusCreated, map[string]any{"sourceId": sourceID, "draft": result})
}

func parseLinkedInExport(filename string, content []byte) ([]fact, error) {
	csvFiles := make(map[string][]byte)
	if strings.EqualFold(path.Ext(filename), ".zip") {
		archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
		if err != nil {
			return nil, err
		}
		for _, file := range archive.File {
			name := strings.ToLower(path.Base(file.Name))
			if !supportedExport(name) || csvFiles[name] != nil {
				continue
			}
			if file.UncompressedSize64 > maxLinkedInCSV {
				return nil, errors.New("export CSV exceeds limit")
			}
			stream, err := file.Open()
			if err != nil {
				return nil, err
			}
			data, err := io.ReadAll(io.LimitReader(stream, maxLinkedInCSV+1))
			stream.Close()
			if err != nil || len(data) > maxLinkedInCSV {
				return nil, errors.New("export CSV is unreadable or too large")
			}
			csvFiles[name] = data
		}
	} else {
		name := strings.ToLower(path.Base(filename))
		if !supportedExport(name) || len(content) > maxLinkedInCSV {
			return nil, errors.New("unsupported export")
		}
		csvFiles[name] = content
	}
	var facts []fact
	for _, table := range exportTables {
		if content := csvFiles[table.file]; len(content) > 0 {
			rows, err := parseExportTable(table, content)
			if err != nil {
				return nil, err
			}
			facts = append(facts, rows...)
		}
	}
	return facts, nil
}

func supportedExport(name string) bool {
	for _, table := range exportTables {
		if name == table.file {
			return true
		}
	}
	return false
}

func parseExportTable(table exportTable, content []byte) ([]fact, error) {
	if !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 {
		return nil, errors.New("invalid CSV encoding")
	}
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(content, []byte("\xef\xbb\xbf"))))
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, err
	}
	find := func(aliases []string) int {
		for i, column := range header {
			for _, alias := range aliases {
				if strings.EqualFold(strings.TrimSpace(column), alias) {
					return i
				}
			}
		}
		return -1
	}
	nameIndex, detailIndex := find(table.names), find(table.details)
	if nameIndex == -1 {
		return nil, errors.New("missing export column")
	}
	var result []fact
	for len(result) < maxFacts/len(exportTables) {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if nameIndex >= len(row) {
			continue
		}
		name := compact(row[nameIndex])
		if name == "" || len(name) > 240 {
			continue
		}
		detail := ""
		if detailIndex >= 0 && detailIndex < len(row) {
			detail = compact(row[detailIndex])
			if len(detail) > 480 {
				detail = ""
			}
		}
		evidence := name
		if detail != "" {
			evidence += " · " + detail
		}
		result = append(result, fact{Kind: table.kind, Name: name, Detail: detail, Evidence: evidence})
	}
	return result, nil
}
