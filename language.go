package main

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	languageChinese = "zh-CN"
	languageEnglish = "en"
)

func init() {
	application.RegisterEvent[string]("language:changed")
}

func (s *AppService) loadLanguage() error {
	var language string
	err := s.db.QueryRow("SELECT value FROM app_settings WHERE key = 'language'").Scan(&language)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("读取界面语言失败: %w", err)
	}
	s.english.Store(language == languageEnglish)
	return nil
}

// GetLanguage returns the saved interface language.
func (s *AppService) GetLanguage() string {
	return s.localized(languageChinese, languageEnglish)
}

// SetLanguage saves the interface language and notifies open windows.
func (s *AppService) SetLanguage(language string) error {
	s.languageLock.Lock()
	defer s.languageLock.Unlock()

	if language != languageChinese && language != languageEnglish {
		return errors.New(s.localized("不支持的界面语言", "Unsupported interface language"))
	}
	if language == s.GetLanguage() {
		return nil
	}
	_, err := s.db.Exec(`
		INSERT INTO app_settings (key, value) VALUES ('language', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, language)
	if err != nil {
		return fmt.Errorf(s.localized("保存界面语言失败: %w", "Could not save the interface language: %w"), err)
	}

	s.english.Store(language == languageEnglish)
	if s.updateTrayLanguage != nil {
		s.updateTrayLanguage()
	}
	if s.app != nil {
		s.app.Event.Emit("language:changed", language)
	}
	return nil
}

func (s *AppService) localized(chinese, english string) string {
	if s.english.Load() {
		return english
	}
	return chinese
}
