package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestPlaybackFitModePersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.db")
	s := openThemeTestService(t, path)
	if got, err := s.GetPlaybackSettings(); err != nil || got.Transition != "fade" || got.TransitionDuration != 500 {
		t.Fatalf("default transition = %+v, %v", got, err)
	}
	var stored string
	if err := s.db.QueryRow("SELECT value FROM app_settings WHERE key = 'fit_mode'").Scan(&stored); err != nil || stored != defaultFitMode {
		t.Fatalf("stored default fit mode = %q, %v", stored, err)
	}
	for _, mode := range []string{"fit", "fill", "stretch", "width", "height"} {
		if err := s.SetPlaybackFitMode(mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetPlaybackFitMode("invalid"); err == nil {
		t.Fatal("expected invalid fit mode to be rejected")
	}
	if err := s.UpdatePlaybackSettings("random", "once"); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdatePlaybackTransition("zoom", 800); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdatePlaybackTransition("invalid", 500); err == nil {
		t.Fatal("expected invalid transition to be rejected")
	}
	if err := s.UpdatePlaybackTransition("fade", 250); err == nil {
		t.Fatal("expected invalid transition duration to be rejected")
	}
	if err := s.close(); err != nil {
		t.Fatal(err)
	}
	s = openThemeTestService(t, path)
	want := PlaybackSettings{PlayMode: "random", RepeatMode: "once", FitMode: "height", Transition: "zoom", TransitionDuration: 800}
	if got, err := s.GetPlaybackSettings(); err != nil || got != want {
		t.Fatalf("restored settings = %+v, %v; want %+v", got, err, want)
	}
}

func TestPlaylistSettingsMigrateAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`
		CREATE TABLE pdf_items (
			id TEXT PRIMARY KEY,
			path TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			page_duration INTEGER NOT NULL DEFAULT 10,
			total_duration INTEGER NOT NULL DEFAULT 60,
			timing_mode TEXT NOT NULL DEFAULT 'page',
			sort_order INTEGER NOT NULL DEFAULT 0,
			file_size INTEGER NOT NULL DEFAULT 0,
			modified_at TEXT NOT NULL DEFAULT '',
			rotation INTEGER NOT NULL DEFAULT 0
		);
		INSERT INTO pdf_items (id, path, name, rotation, sort_order) VALUES
			('pdf', 'demo.pdf', 'demo.pdf', 90, 0),
			('img', 'slide.png', 'slide.png', 0, 1);
	`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s := openThemeTestService(t, path)
	checkItems := func(pdfCount, imageCount int64, pdfMode, imageMode string) {
		t.Helper()
		items, err := s.ListPDFs()
		if err != nil || len(items) != 2 {
			t.Fatalf("playlist after migration = %+v, %v", items, err)
		}
		if items[0].Rotation != 90 || items[0].PlayCount != pdfCount || items[1].PlayCount != imageCount ||
			items[0].FitMode != pdfMode || items[1].FitMode != imageMode {
			t.Fatalf("unexpected playlist settings: %+v", items)
		}
	}
	checkItems(0, 0, "inherit", "inherit")
	s.playbackState.Active = true
	s.playbackSession = 1
	for i, id := range []string{"pdf", "img", "pdf", "removed"} {
		if err := s.FinishPlaybackVisit("1", uint64(i+1), id, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetFileFitMode("pdf", "fill"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFileFitMode("img", "width"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFileFitMode("pdf", "invalid"); err == nil {
		t.Fatal("invalid file display mode was accepted")
	}
	if err := s.SetFileFitMode("missing", "width"); err == nil {
		t.Fatal("expected error for missing playlist entry")
	}
	if err := s.UpdatePDFSettings("pdf", true, 5, 60, "page", 90); err != nil {
		t.Fatal(err)
	}
	checkItems(2, 1, "fill", "width")
	if err := s.close(); err != nil {
		t.Fatal(err)
	}
	s = openThemeTestService(t, path)
	checkItems(2, 1, "fill", "width")
	if settings, err := s.GetPlaybackSettings(); err != nil || settings.FitMode != defaultFitMode {
		t.Fatalf("per-file override changed global fit mode: %+v, %v", settings, err)
	}
	if err := s.SetFileFitMode("pdf", "inherit"); err != nil {
		t.Fatal(err)
	}
	checkItems(2, 1, "inherit", "width")
}
