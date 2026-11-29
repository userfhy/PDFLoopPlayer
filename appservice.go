package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	_ "modernc.org/sqlite"
)

type PDFItem struct {
	ID            string `json:"id"`
	Path          string `json:"path"`
	Name          string `json:"name"`
	Enabled       bool   `json:"enabled"`
	PageDuration  int    `json:"pageDuration"`
	TotalDuration int    `json:"totalDuration"`
	TimingMode    string `json:"timingMode"`
	SortOrder     int    `json:"sortOrder"`
	FileSize      int64  `json:"fileSize"`
	ModifiedAt    string `json:"modifiedAt"`
	Rotation      int    `json:"rotation"`
}

type ScreenOption struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsPrimary bool   `json:"isPrimary"`
}

type AppService struct {
	db           *sql.DB
	app          *application.App
	playbackLock sync.Mutex
}

func NewAppService() (*AppService, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("获取用户配置目录失败: %w", err)
	}
	dataDir := filepath.Join(configDir, "PDFLoopPlayer")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}

	db, err := sql.Open("sqlite", filepath.Join(dataDir, "pdf-loop-player.db"))
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 失败: %w", err)
	}
	db.SetMaxOpenConns(1)

	s := &AppService{db: db}
	if err := s.initDB(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *AppService) setApplication(app *application.App) {
	s.app = app
}

func (s *AppService) close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *AppService) initDB() error {
	_, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS pdf_items (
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
		CREATE INDEX IF NOT EXISTS idx_pdf_items_sort ON pdf_items(sort_order);
	`)
	if err != nil {
		return fmt.Errorf("初始化数据库表失败: %w", err)
	}

	rows, err := s.db.Query(`PRAGMA table_info(pdf_items)`)
	if err != nil {
		return fmt.Errorf("检查播放列表数据库结构失败: %w", err)
	}
	hasRotation := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return fmt.Errorf("读取播放列表数据库结构失败: %w", err)
		}
		if name == "rotation" {
			hasRotation = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("读取播放列表数据库结构失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("关闭数据库结构查询失败: %w", err)
	}
	if !hasRotation {
		if _, err := s.db.Exec(`ALTER TABLE pdf_items ADD COLUMN rotation INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("升级播放列表数据库失败: %w", err)
		}
	}
	return nil
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ListPDFs 返回播放列表，按 sort_order 升序排列。
func (s *AppService) ListPDFs() ([]PDFItem, error) {
	rows, err := s.db.Query(`
		SELECT id, path, name, enabled, page_duration, total_duration,
		       timing_mode, sort_order, file_size, modified_at, rotation
		FROM pdf_items ORDER BY sort_order ASC, name COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]PDFItem, 0)
	for rows.Next() {
		var item PDFItem
		var enabled int
		if err := rows.Scan(
			&item.ID, &item.Path, &item.Name, &enabled,
			&item.PageDuration, &item.TotalDuration, &item.TimingMode,
			&item.SortOrder, &item.FileSize, &item.ModifiedAt, &item.Rotation,
		); err != nil {
			return nil, err
		}
		item.Enabled = enabled == 1
		items = append(items, item)
	}
	return items, rows.Err()
}

// PickPDFs 使用 Windows 原生文件选择框添加一个或多个 PDF。
func (s *AppService) PickPDFs() ([]PDFItem, error) {
	if s.app == nil {
		return nil, fmt.Errorf("应用尚未初始化")
	}
	paths, err := s.app.Dialog.OpenFile().
		SetTitle("选择要加入播放列表的 PDF").
		AddFilter("PDF 文件", "*.pdf").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		PromptForMultipleSelection()
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return s.ListPDFs()
	}
	if err := s.addPDFPaths(paths); err != nil {
		return nil, err
	}
	return s.ListPDFs()
}

// PickFolder 选择一个目录，将目录第一层中的 PDF 加入播放列表。
func (s *AppService) PickFolder() ([]PDFItem, error) {
	if s.app == nil {
		return nil, fmt.Errorf("应用尚未初始化")
	}
	folder, err := s.app.Dialog.OpenFile().
		SetTitle("选择包含 PDF 的文件夹").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		PromptForSingleSelection()
	if err != nil {
		return nil, err
	}
	if folder == "" {
		return s.ListPDFs()
	}
	return s.ScanFolder(folder)
}

// ScanFolder 扫描目录第一层的 PDF；不会递归扫描子目录。
func (s *AppService) ScanFolder(folder string) ([]PDFItem, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return nil, fmt.Errorf("目录不能为空")
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, fmt.Errorf("读取目录失败: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})

	paths := make([]string, 0)
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".pdf") {
			continue
		}
		paths = append(paths, filepath.Join(folder, entry.Name()))
	}
	if err := s.addPDFPaths(paths); err != nil {
		return nil, err
	}
	return s.ListPDFs()
}

// AddPDFPaths 将指定路径的 PDF 加入播放列表。
func (s *AppService) AddPDFPaths(paths []string) ([]PDFItem, error) {
	if err := s.addPDFPaths(paths); err != nil {
		return nil, err
	}
	return s.ListPDFs()
}

func (s *AppService) addPDFPaths(paths []string) error {
	for _, rawPath := range paths {
		path := strings.TrimSpace(rawPath)
		if path == "" {
			continue
		}
		if !strings.EqualFold(filepath.Ext(path), ".pdf") {
			continue
		}
		absPath, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		info, err := os.Stat(absPath)
		if err != nil {
			return fmt.Errorf("文件不可访问 %s: %w", absPath, err)
		}
		if info.IsDir() {
			continue
		}

		id, err := newID()
		if err != nil {
			return err
		}
		_, err = s.db.Exec(`
			INSERT OR IGNORE INTO pdf_items
			(id, path, name, enabled, page_duration, total_duration,
			 timing_mode, sort_order, file_size, modified_at)
			VALUES (?, ?, ?, 1, 10, 60, 'page',
			        (SELECT COALESCE(MAX(sort_order), -1) + 1 FROM pdf_items), ?, ?)
		`, id, absPath, filepath.Base(absPath), info.Size(), info.ModTime().Format(time.RFC3339))
		if err != nil {
			return fmt.Errorf("写入播放列表失败: %w", err)
		}
	}
	return nil
}

func (s *AppService) UpdatePDFSettings(id string, enabled bool, pageDuration int, totalDuration int, timingMode string, rotation int) error {
	if pageDuration < 1 || pageDuration > 3600 {
		return fmt.Errorf("每页停留时间必须在 1 到 3600 秒之间")
	}
	if totalDuration < 1 || totalDuration > 86400 {
		return fmt.Errorf("整个 PDF 播放时长必须在 1 到 86400 秒之间")
	}
	if timingMode != "page" && timingMode != "document" {
		return fmt.Errorf("不支持的计时模式")
	}
	if rotation != 0 && rotation != 90 && rotation != 180 && rotation != 270 {
		return fmt.Errorf("旋转角度必须为 0、90、180 或 270 度")
	}
	enabledInt := 0
	if enabled {
		enabledInt = 1
	}
	result, err := s.db.Exec(`
		UPDATE pdf_items
		SET enabled=?, page_duration=?, total_duration=?, timing_mode=?, rotation=?
		WHERE id=?
	`, enabledInt, pageDuration, totalDuration, timingMode, rotation, id)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("没有找到对应的 PDF 记录")
	}
	return nil
}

func (s *AppService) DeletePDF(id string) error {
	result, err := s.db.Exec(`DELETE FROM pdf_items WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("记录不存在或已删除")
	}
	return nil
}

// MovePDF direction: -1 上移，1 下移。
func (s *AppService) MovePDF(id string, direction int) error {
	if direction != -1 && direction != 1 {
		return fmt.Errorf("移动方向只能是 -1 或 1")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.Query(`SELECT id FROM pdf_items ORDER BY sort_order ASC, name COLLATE NOCASE ASC`)
	if err != nil {
		return err
	}
	ids := make([]string, 0)
	for rows.Next() {
		var current string
		if err := rows.Scan(&current); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, current)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	index := -1
	for i, current := range ids {
		if current == id {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("记录不存在")
	}
	target := index + direction
	if target < 0 || target >= len(ids) {
		return nil
	}
	ids[index], ids[target] = ids[target], ids[index]
	for i, current := range ids {
		if _, err := tx.Exec(`UPDATE pdf_items SET sort_order=? WHERE id=?`, i, current); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetPDFData 返回 PDF 的原始字节；Wails 会将 []byte 映射为 Base64 字符串。
func (s *AppService) GetPDFData(id string) ([]byte, error) {
	var path string
	if err := s.db.QueryRow(`SELECT path FROM pdf_items WHERE id=?`, id).Scan(&path); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 PDF 失败: %w", err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("PDF 文件为空")
	}
	return data, nil
}

// ListScreens returns available displays for the playback destination selector.
func (s *AppService) ListScreens() ([]ScreenOption, error) {
	if s.app == nil {
		return nil, fmt.Errorf("application is not initialized")
	}
	screens := s.app.Screen.GetAll()
	options := make([]ScreenOption, 0, len(screens))
	for _, screen := range screens {
		if screen == nil {
			continue
		}
		name := strings.TrimSpace(screen.Name)
		if name == "" {
			name = fmt.Sprintf("Display %d", len(options)+1)
		}
		options = append(options, ScreenOption{ID: screen.ID, Name: name, IsPrimary: screen.IsPrimary})
	}
	return options, nil
}

// OpenPlaybackWindow opens the playback view fullscreen on the requested display.
// Use "current" to follow the active control window, or "primary" as a fallback.
func (s *AppService) OpenPlaybackWindow(screenID string) error {
	if s.app == nil {
		return fmt.Errorf("application is not initialized")
	}
	s.playbackLock.Lock()
	defer s.playbackLock.Unlock()

	var target *application.Screen
	switch screenID {
	case "", "current":
		if current := s.app.Window.Current(); current != nil {
			target, _ = current.GetScreen()
		}
	case "primary":
		for _, screen := range s.app.Screen.GetAll() {
			if screen.IsPrimary {
				target = screen
				break
			}
		}
	default:
		for _, screen := range s.app.Screen.GetAll() {
			if screen.ID == screenID {
				target = screen
				break
			}
		}
		if target == nil {
			return fmt.Errorf("requested display was not found; refresh the display list and try again")
		}
	}
	if target == nil {
		for _, screen := range s.app.Screen.GetAll() {
			if screen.IsPrimary {
				target = screen
				break
			}
		}
	}
	if target == nil {
		return fmt.Errorf("no available display")
	}

	if existing, ok := s.app.Window.GetByName("pdf-playback"); ok {
		existing.Close()
	}
	window := s.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "pdf-playback",
		Title:            "PDFLoopPlayer Playback",
		URL:              "/?playback=1",
		Width:            target.WorkArea.Width,
		Height:           target.WorkArea.Height,
		X:                0,
		Y:                0,
		Screen:           target,
		InitialPosition:  application.WindowXY,
		StartState:       application.WindowStateFullscreen,
		Frameless:        true,
		BackgroundColour: application.RGBA{Red: 0, Green: 0, Blue: 0, Alpha: 255},
	})
	window.Show()
	return nil
}

// ClosePlaybackWindow closes the dedicated playback window when it is open.
func (s *AppService) ClosePlaybackWindow() {
	if s.app == nil {
		return
	}
	if window, ok := s.app.Window.GetByName("pdf-playback"); ok {
		window.Close()
	}
}
