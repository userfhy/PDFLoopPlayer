package main

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func openThemeTestService(t *testing.T, path string) *AppService {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s := &AppService{db: db}
	if err := s.initDB(); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestThemePersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.db")
	s := openThemeTestService(t, path)
	if got, err := s.GetTheme(); err != nil || got != themeLight {
		t.Fatalf("default theme = %q, %v; want %q", got, err, themeLight)
	}
	defaults := map[string]string{
		"play_mode":   "sequential",
		"repeat_mode": "loop",
		"language":    "en",
		"theme":       "light",
	}
	for key, want := range defaults {
		var got string
		if err := s.db.QueryRow("SELECT value FROM app_settings WHERE key = ?", key).Scan(&got); err != nil {
			t.Fatalf("read default %s: %v", key, err)
		}
		if got != want {
			t.Errorf("default %s = %q, want %q", key, got, want)
		}
	}
	for _, want := range []string{themeDark, themeLight} {
		if err := s.SetTheme(want); err != nil {
			t.Fatal(err)
		}
		if got, err := s.GetTheme(); err != nil || got != want {
			t.Fatalf("saved theme = %q, %v; want %q", got, err, want)
		}
		if err := s.close(); err != nil {
			t.Fatal(err)
		}
		s = openThemeTestService(t, path)
		if got, err := s.GetTheme(); err != nil || got != want {
			t.Fatalf("restored theme = %q, %v; want %q", got, err, want)
		}
	}
}

func TestInvalidThemeDoesNotChangePreference(t *testing.T) {
	s := openThemeTestService(t, filepath.Join(t.TempDir(), "settings.db"))
	if err := s.SetTheme(themeDark); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTheme("invalid"); err == nil {
		t.Fatal("expected invalid theme to be rejected")
	}
	if got, err := s.GetTheme(); err != nil || got != themeDark {
		t.Fatalf("theme after invalid update = %q, %v; want %q", got, err, themeDark)
	}
}
