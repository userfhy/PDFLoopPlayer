package main

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const defaultFitMode = "fit"

type PlaybackCountUpdate struct {
	ID        string `json:"id"`
	PlayCount int64  `json:"playCount"`
}

type FileFitModeUpdate struct {
	ID      string `json:"id"`
	FitMode string `json:"fitMode"`
}

func init() {
	application.RegisterEvent[FileFitModeUpdate]("playback:file-fit-mode-changed")
	application.RegisterEvent[PlaybackCountUpdate]("playback:count-changed")
}

func validFitMode(mode string) bool {
	switch mode {
	case defaultFitMode, "fill", "stretch", "width", "height":
		return true
	}
	return false
}

// SetPlaybackFitMode saves the last display mode for future playback windows.
func (s *AppService) SetPlaybackFitMode(mode string) error {
	if !validFitMode(mode) {
		return errors.New(s.localized("不支持的播放显示模式", "Unsupported playback display mode"))
	}
	if _, err := s.db.Exec(`
		INSERT INTO app_settings (key, value) VALUES ('fit_mode', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, mode); err != nil {
		return fmt.Errorf(s.localized("保存播放显示模式失败: %w", "Could not save the playback display mode: %w"), err)
	}
	return nil
}

// SetFileFitMode saves a display mode override for one playlist entry.
func (s *AppService) SetFileFitMode(id, mode string) error {
	if mode != "inherit" && !validFitMode(mode) {
		return errors.New(s.localized("不支持的播放显示模式", "Unsupported playback display mode"))
	}
	result, err := s.db.Exec("UPDATE pdf_items SET fit_mode = ? WHERE id = ?", mode, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New(s.localized("没有找到对应的文件记录", "The playlist item was not found"))
	}
	if s.app != nil {
		s.app.Event.Emit("playback:file-fit-mode-changed", FileFitModeUpdate{ID: id, FitMode: mode})
	}
	return nil
}

// FinishPlaybackVisit retires the bookmark and counts a complete visit in the same transaction.
func (s *AppService) FinishPlaybackVisit(session string, sequence uint64, id string, completed bool) error {
	s.stateLock.Lock()
	if !s.sessionMatches(session) || sequence <= s.playbackCompletion {
		s.stateLock.Unlock()
		return nil
	}
	update, err := s.finishPlaybackVisitLocked(id, completed)
	if err == nil {
		s.playbackCheckpoint = nil
		s.playbackReport = max(s.playbackReport, sequence)
		s.playbackCompletion = sequence
	}
	s.stateLock.Unlock()
	if err != nil {
		return fmt.Errorf(s.localized("保存播放次数失败: %w", "Could not save the play count: %w"), err)
	}
	if update != nil && s.app != nil {
		s.app.Event.Emit("playback:count-changed", *update)
	}
	return nil
}

func (s *AppService) finishPlaybackVisitLocked(id string, completed bool) (*PlaybackCountUpdate, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var update *PlaybackCountUpdate
	if completed {
		update = &PlaybackCountUpdate{ID: id}
		err = tx.QueryRow(`
			UPDATE pdf_items SET play_count = play_count + 1 WHERE id = ?
			RETURNING play_count
		`, id).Scan(&update.PlayCount)
		if errors.Is(err, sql.ErrNoRows) {
			update = nil // The entry was removed while it was playing.
		} else if err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec("DELETE FROM playback_bookmark WHERE slot = 1"); err != nil {
		return nil, err
	}
	return update, tx.Commit()
}
