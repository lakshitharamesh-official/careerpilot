package profile

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestLinkedInArchiveUsesOnlySupportedFiles(t *testing.T) {
	var body bytes.Buffer
	archive := zip.NewWriter(&body)
	for name, content := range map[string]string{
		"Skills.csv":      "Name\nGo\n",
		"Positions.csv":   "Company Name,Title\nExample,Engineer\n",
		"Connections.csv": "Name\nContact that should not be imported\n",
	} {
		file, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	facts, err := parseLinkedInExport("data.zip", body.Bytes())
	if err != nil || len(facts) != 2 || facts[0].Name != "Go" || facts[1].Name != "Engineer" || facts[1].Detail != "Example" {
		t.Fatalf("unexpected import: %v, %v", facts, err)
	}
}
