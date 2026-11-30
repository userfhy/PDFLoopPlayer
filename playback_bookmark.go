package main

import (
	"database/sql"
	"errors"
	"log"
	"os"
	"strconv"
	"time"
)

// PlaybackBookmark is the last displayed frame, not an in-flight page request.
type PlaybackBookmark struct {
	ItemID            string `json:"itemId"`
	ItemName          string `json:"itemName"`
	MediaType         string `json:"mediaType"`
	PageNumber        int    `json:"pageNumber"`
	TotalPages        int    `json:"totalPages"`
	RemainingMs       int64  `json:"remainingMs"`
	PlayedThroughPage int    `json:"playedThroughPage"`
	UpdatedAt         string `json:"updatedAt"`
}

type playbackCheckpoint struct {
	bookmark PlaybackBookmark
	deadline time.Time
}

const bookmarkWriteInterval = 5 * time.Second

// GetPlaybackBookmark reads the last position stored in SQLite.
func (s *AppService) GetPlaybackBookmark() (*PlaybackBookmark, error) {
	var b PlaybackBookmark
	err := s.db.QueryRow(`
		SELECT item_id, item_name, media_type, page_number, total_pages, remaining_ms, played_through_page, updated_at
		FROM playback_bookmark WHERE slot = 1
	`).Scan(&b.ItemID, &b.ItemName, &b.MediaType, &b.PageNumber, &b.TotalPages, &b.RemainingMs, &b.PlayedThroughPage, &b.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// ResumePlaybackWindow opens the selected screen with the saved playback position.
func (s *AppService) ResumePlaybackWindow(screenID string) error {
	return s.openPlaybackWindow(screenID, true)
}

func (s *AppService) checkResumeBookmark() error {
	b, err := s.GetPlaybackBookmark()
	if err != nil {
		return err
	}
	unavailable := errors.New(s.localized("上次播放位置不可恢复：文件已移除、停用或无法读取。", "The last playback position is unavailable: the file was removed, disabled, or cannot be read."))
	if b == nil {
		return unavailable
	}
	var path string
	err = s.db.QueryRow("SELECT path FROM pdf_items WHERE id = ? AND enabled = 1", b.ItemID).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return unavailable
	}
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return unavailable
	}
	file, err := os.Open(path)
	if err != nil {
		return unavailable
	}
	return file.Close()
}

func (s *AppService) sessionMatches(session string) bool {
	return s.playbackState.Active && session == strconv.FormatUint(s.playbackSession, 10)
}

// updateBookmarkLocked keeps the latest position in memory but throttles countdown writes.
func (s *AppService) updateBookmarkLocked(position *PlaybackBookmark, paused bool, now time.Time) {
	if position == nil || position.ItemID == "" || position.PageNumber < 1 || position.PageNumber > position.TotalPages {
		return
	}
	b := *position
	b.RemainingMs = max(0, min(b.RemainingMs, int64(24*time.Hour/time.Millisecond)))
	b.PlayedThroughPage = max(0, min(b.PlayedThroughPage, b.TotalPages))
	previous := s.playbackCheckpoint
	checkpoint := &playbackCheckpoint{bookmark: b}
	if !paused {
		checkpoint.deadline = now.Add(time.Duration(b.RemainingMs) * time.Millisecond)
	}
	s.playbackCheckpoint = checkpoint
	if previous == nil || previous.bookmark.ItemID != b.ItemID || previous.bookmark.PageNumber != b.PageNumber ||
		previous.deadline.IsZero() != paused || (!paused && now.Sub(s.bookmarkWrittenAt) >= bookmarkWriteInterval) {
		s.flushBookmarkLocked(now)
	}
}

func (s *AppService) flushBookmarkLocked(now time.Time) {
	if s.playbackCheckpoint == nil {
		return
	}
	b := s.playbackCheckpoint.bookmark
	if deadline := s.playbackCheckpoint.deadline; !deadline.IsZero() {
		b.RemainingMs = max(0, deadline.Sub(now).Milliseconds())
	}
	_, err := s.db.Exec(`
		INSERT INTO playback_bookmark (slot, item_id, item_name, media_type, page_number, total_pages, remaining_ms, played_through_page, updated_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(slot) DO UPDATE SET item_id=excluded.item_id, item_name=excluded.item_name,
			media_type=excluded.media_type, page_number=excluded.page_number, total_pages=excluded.total_pages,
			remaining_ms=excluded.remaining_ms, played_through_page=excluded.played_through_page, updated_at=excluded.updated_at
	`, b.ItemID, b.ItemName, b.MediaType, b.PageNumber, b.TotalPages, b.RemainingMs, b.PlayedThroughPage, now.Format(time.RFC3339Nano))
	if err != nil {
		log.Printf("Could not save playback bookmark: %v", err)
		return
	}
	s.bookmarkWrittenAt = now
}

func (s *AppService) flushPlaybackBookmark() {
	s.stateLock.Lock()
	defer s.stateLock.Unlock()
	s.flushBookmarkLocked(time.Now())
}
