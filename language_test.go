package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func openLanguageTestService(t *testing.T, path string) *AppService {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	s := &AppService{db: db}
	if err := s.initDB(); err != nil {
		t.Fatal(err)
	}
	if err := s.loadLanguage(); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestInterfaceLanguagePersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.db")
	s := openLanguageTestService(t, path)
	if got := s.GetLanguage(); got != languageEnglish {
		t.Fatalf("default language = %q, want %q", got, languageEnglish)
	}
	for _, want := range []string{languageEnglish, languageChinese} {
		if err := s.SetLanguage(want); err != nil {
			t.Fatal(err)
		}
		if got := s.GetLanguage(); got != want {
			t.Fatalf("updated language = %q, want %q", got, want)
		}
		if err := s.close(); err != nil {
			t.Fatal(err)
		}
		s = openLanguageTestService(t, path)
		if got := s.GetLanguage(); got != want {
			t.Fatalf("restored language = %q, want %q", got, want)
		}
	}
}

func TestInvalidLanguageDoesNotChangePreference(t *testing.T) {
	s := openLanguageTestService(t, filepath.Join(t.TempDir(), "settings.db"))
	if err := s.SetLanguage(languageEnglish); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLanguage("invalid"); err == nil {
		t.Fatal("expected invalid language to be rejected")
	}
	if got := s.GetLanguage(); got != languageEnglish {
		t.Fatalf("language after invalid update = %q, want %q", got, languageEnglish)
	}
	if _, err := s.ScanFolder(""); err == nil || err.Error() != "The folder path cannot be empty" {
		t.Fatalf("expected English folder validation error, got %v", err)
	}
}
