package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func expectPlaybackBookmark(t *testing.T, s *AppService, page int, remaining int64) {
	t.Helper()
	b, err := s.GetPlaybackBookmark()
	if err != nil {
		t.Fatal(err)
	}
	if page == 0 {
		if b != nil {
			t.Fatalf("expected no bookmark, got %+v", b)
		}
		return
	}
	if b == nil || b.ItemID != "pdf" || b.PageNumber != page || b.RemainingMs != remaining {
		t.Fatalf("bookmark = %+v, want page %d with %d ms remaining", b, page, remaining)
	}
}

func TestPlaybackBookmarkCheckpointAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.db")
	s := openThemeTestService(t, path)
	expectPlaybackBookmark(t, s, 0, 0)

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b := &PlaybackBookmark{ItemID: "pdf", ItemName: "example.pdf", MediaType: "pdf", PageNumber: 1, TotalPages: 3, RemainingMs: 9000, PlayedThroughPage: 1}
	s.updateBookmarkLocked(b, false, now)
	expectPlaybackBookmark(t, s, 1, 9000)
	b.RemainingMs = 8000
	s.updateBookmarkLocked(b, false, now.Add(time.Second))
	expectPlaybackBookmark(t, s, 1, 9000) // Frequent same-page reports stay in memory.
	b.RemainingMs = 4000
	s.updateBookmarkLocked(b, false, now.Add(5*time.Second))
	expectPlaybackBookmark(t, s, 1, 4000)

	b.PageNumber, b.PlayedThroughPage, b.RemainingMs = 2, 2, 9000
	s.updateBookmarkLocked(b, false, now.Add(6*time.Second))
	expectPlaybackBookmark(t, s, 2, 9000)
	b.RemainingMs = 8000
	s.updateBookmarkLocked(b, true, now.Add(7*time.Second))
	expectPlaybackBookmark(t, s, 2, 8000)
	s.flushBookmarkLocked(now.Add(time.Minute))
	expectPlaybackBookmark(t, s, 2, 8000) // Paused time does not elapse.

	if err := s.close(); err != nil {
		t.Fatal(err)
	}
	reopened := openThemeTestService(t, path)
	expectPlaybackBookmark(t, reopened, 2, 8000)
	got, err := reopened.GetPlaybackBookmark()
	if err != nil || got == nil || got.PlayedThroughPage != 2 || got.TotalPages != 3 || got.ItemName != "example.pdf" || got.UpdatedAt == "" {
		t.Fatalf("incomplete restored bookmark: %+v, %v", got, err)
	}
}

func TestPlaybackBookmarkIgnoresStaleAndUnrenderedReports(t *testing.T) {
	s := openThemeTestService(t, filepath.Join(t.TempDir(), "settings.db"))
	s.playbackSession = 2
	s.playbackState = PlaybackState{Active: true}
	frame := PlaybackState{PageNumber: 2, TotalPages: 3, ItemName: "example.pdf", SecondsLeft: 8}
	b := &PlaybackBookmark{ItemID: "pdf", PageNumber: 2, TotalPages: 3, RemainingMs: 8000}
	s.ReportPlaybackState("1", 1, frame, b)
	expectPlaybackBookmark(t, s, 0, 0)
	s.ReportPlaybackState("2", 2, frame, b)
	expectPlaybackBookmark(t, s, 2, 8000)
	b.PageNumber = 1
	s.ReportPlaybackState("2", 1, PlaybackState{PageNumber: 1}, b)
	s.ReportPlaybackState("2", 3, PlaybackState{PageNumber: 3, ItemName: "unrendered", ErrorMessage: "rendering"}, nil)
	if got := s.GetPlaybackState(); got.PageNumber != 2 || got.ItemName != frame.ItemName || got.SecondsLeft != 8 || got.ErrorMessage != "rendering" {
		t.Fatalf("rendering replaced the last visible frame: %+v", got)
	}
	expectPlaybackBookmark(t, s, 2, 8000)

	// Flush the latest in-memory time rather than the last throttled write.
	s.playbackCheckpoint.deadline = time.Now().Add(-time.Second)
	s.clearPlaybackSession(2)
	s.ReportPlaybackState("2", 4, frame, b)
	expectPlaybackBookmark(t, s, 2, 0)
}

func TestFinishPlaybackVisitRetiresBookmarkOnce(t *testing.T) {
	s := openThemeTestService(t, filepath.Join(t.TempDir(), "settings.db"))
	if _, err := s.db.Exec("INSERT INTO pdf_items (id, name, path) VALUES ('pdf', 'example.pdf', 'example.pdf')"); err != nil {
		t.Fatal(err)
	}
	s.playbackSession = 1
	s.playbackState = PlaybackState{Active: true}
	b := &PlaybackBookmark{ItemID: "pdf", PageNumber: 3, TotalPages: 3, PlayedThroughPage: 3}
	frame := PlaybackState{PageNumber: 3, TotalPages: 3}
	s.ReportPlaybackState("1", 1, frame, b)
	expectPlaybackBookmark(t, s, 3, 0)
	for _, visit := range []struct {
		session  string
		sequence uint64
	}{{"0", 2}, {"1", 2}, {"1", 2}} {
		if err := s.FinishPlaybackVisit(visit.session, visit.sequence, "pdf", true); err != nil {
			t.Fatal(err)
		}
	}
	s.ReportPlaybackState("1", 1, frame, b) // Late report must not recreate the completed bookmark.
	expectPlaybackBookmark(t, s, 0, 0)
	b.PlayedThroughPage = 0
	s.ReportPlaybackState("1", 3, frame, b)
	if err := s.FinishPlaybackVisit("1", 4, "pdf", false); err != nil {
		t.Fatal(err)
	}
	s.clearPlaybackSession(1)
	expectPlaybackBookmark(t, s, 0, 0)
	var count int
	if err := s.db.QueryRow("SELECT play_count FROM pdf_items WHERE id = 'pdf'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("play count = %d, %v; want 1", count, err)
	}
}

func TestResumeBookmarkRequiresEnabledReadableFile(t *testing.T) {
	dir := t.TempDir()
	s := openThemeTestService(t, filepath.Join(dir, "settings.db"))
	if err := s.checkResumeBookmark(); err == nil {
		t.Fatal("no-bookmark resume succeeded")
	}
	path := filepath.Join(dir, "example.pdf")
	if _, err := s.db.Exec("INSERT INTO pdf_items (id, name, path) VALUES ('pdf', 'example.pdf', ?)", path); err != nil {
		t.Fatal(err)
	}
	s.updateBookmarkLocked(&PlaybackBookmark{ItemID: "pdf", PageNumber: 1, TotalPages: 1}, true, time.Now())
	if err := s.checkResumeBookmark(); err == nil {
		t.Fatal("missing-file resume succeeded")
	}
	if err := os.WriteFile(path, []byte("media"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.checkResumeBookmark(); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"UPDATE pdf_items SET enabled = 0", "DELETE FROM pdf_items"} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
		if err := s.checkResumeBookmark(); err == nil {
			t.Fatalf("resume unexpectedly succeeded after %q", query)
		}
	}
}
