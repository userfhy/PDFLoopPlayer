package main

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	themeLight = "light"
	themeDark  = "dark"
)

func init() {
	application.RegisterEvent[string]("theme:changed")
}

// GetTheme returns the saved application theme, defaulting to light.
func (s *AppService) GetTheme() (string, error) {
	var theme string
	err := s.db.QueryRow("SELECT value FROM app_settings WHERE key = 'theme'").Scan(&theme)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return themeLight, nil
		}
		return themeLight, fmt.Errorf("read theme preference: %w", err)
	}
	if theme != themeLight && theme != themeDark {
		return themeLight, nil
	}
	return theme, nil
}

// SetTheme saves the application theme and notifies other open windows.
func (s *AppService) SetTheme(theme string) error {
	if theme != themeLight && theme != themeDark {
		return errors.New(s.localized("不支持的界面主题", "Unsupported interface theme"))
	}
	s.themeLock.Lock()
	defer s.themeLock.Unlock()
	if _, err := s.db.Exec(`
		INSERT INTO app_settings (key, value) VALUES ('theme', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, theme); err != nil {
		return fmt.Errorf(s.localized("保存界面主题失败: %w", "Could not save the interface theme: %w"), err)
	}
	if s.app != nil {
		s.app.Event.Emit("theme:changed", theme)
	}
	return nil
}
