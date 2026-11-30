package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTXTImportsAndReads(t *testing.T) {
	dir := t.TempDir()
	s := openThemeTestService(t, filepath.Join(t.TempDir(), "settings.db"))
	text := []byte("你好，世界！\r\nSecond line")
	path := filepath.Join(dir, "slides.TXT")
	if err := os.WriteFile(path, text, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unsupported.docx"), []byte("ignored"), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := s.ScanFolder(dir)
	if err != nil || len(items) != 1 || items[0].MediaType != "text" || items[0].Name != "slides.TXT" {
		t.Fatalf("scanned items = %+v, %v", items, err)
	}
	added, err := s.AddPDFPaths([]string{path})
	if err != nil || len(added) != 1 || added[0].ID != items[0].ID {
		t.Fatalf("adding the same TXT path duplicated the entry: %+v, %v", added, err)
	}
	if got, err := s.GetPDFData(items[0].ID); err != nil || !bytes.Equal(got, text) {
		t.Fatalf("TXT read = %q, %v", got, err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte{'a'}, maxTextFileBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetPDFData(items[0].ID); got != nil || err == nil || !strings.Contains(err.Error(), "2 MiB") {
		t.Fatalf("oversized TXT read returned %d bytes, %v", len(got), err)
	}
}
