package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	_ "modernc.org/sqlite"
)

type PDFItem struct {
	ID            string `json:"id"`
	Path          string `json:"path"`
	Name          string `json:"name"`
	MediaType     string `json:"mediaType"`
	Enabled       bool   `json:"enabled"`
	PageDuration  int    `json:"pageDuration"`
	TotalDuration int    `json:"totalDuration"`
	TimingMode    string `json:"timingMode"`
	SortOrder     int    `json:"sortOrder"`
	FileSize      int64  `json:"fileSize"`
	ModifiedAt    string `json:"modifiedAt"`
	Rotation      int    `json:"rotation"`
	PlayCount     int64  `json:"playCount"`
	FitMode       string `json:"fitMode"`
}

type ScreenOption struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsPrimary bool   `json:"isPrimary"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

type PlaybackSettings struct {
	PlayMode           string `json:"playMode"`
	RepeatMode         string `json:"repeatMode"`
	FitMode            string `json:"fitMode"`
	Transition         string `json:"transition"`
	TransitionDuration int    `json:"transitionDuration"`
}

type PlaybackState struct {
	Revision     uint64 `json:"revision"`
	Active       bool   `json:"active"`
	Remote       bool   `json:"remote"`
	ScreenName   string `json:"screenName"`
	ItemName     string `json:"itemName"`
	ItemIndex    int    `json:"itemIndex"`
	TotalItems   int    `json:"totalItems"`
	PageNumber   int    `json:"pageNumber"`
	TotalPages   int    `json:"totalPages"`
	MediaType    string `json:"mediaType"`
	PlayMode     string `json:"playMode"`
	RepeatMode   string `json:"repeatMode"`
	FitMode      string `json:"fitMode"`
	Paused       bool   `json:"paused"`
	SecondsLeft  int    `json:"secondsLeft"`
	Progress     int    `json:"progress"`
	Rotation     int    `json:"rotation"`
	ErrorMessage string `json:"errorMessage"`
}

type PlaybackCommand struct {
	Action string `json:"action"`
	Value  string `json:"value"`
}

type AppService struct {
	db                 *sql.DB
	app                *application.App
	mainWindow         application.Window
	playbackLock       sync.Mutex
	stateLock          sync.Mutex
	playbackState      PlaybackState
	playbackSession    uint64
	playbackReport     uint64
	playbackCompletion uint64
	playbackCheckpoint *playbackCheckpoint
	bookmarkWrittenAt  time.Time
	english            atomic.Bool
	languageLock       sync.Mutex
	themeLock          sync.Mutex
	updateTrayLanguage func()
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
	if err := s.loadLanguage(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *AppService) setApplication(app *application.App) {
	s.app = app
}

func (s *AppService) setMainWindow(window application.Window) {
	s.mainWindow = window
}

func mediaTypeForPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".pdf":
		return "pdf"
	case ".txt":
		return "text"
	case ".png", ".jpg", ".jpeg", ".webp", ".bmp", ".gif", ".svg", ".avif":
		return "image"
	default:
		return ""
	}
}

func isSupportedMediaPath(path string) bool {
	return mediaTypeForPath(path) != ""
}

func (s *AppService) close() error {
	if s.db != nil {
		s.flushPlaybackBookmark()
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
			rotation INTEGER NOT NULL DEFAULT 0,
			play_count INTEGER NOT NULL DEFAULT 0,
			fit_mode TEXT NOT NULL DEFAULT 'inherit'
		);
		CREATE INDEX IF NOT EXISTS idx_pdf_items_sort ON pdf_items(sort_order);
		CREATE TABLE IF NOT EXISTS playback_bookmark (
			slot INTEGER PRIMARY KEY CHECK (slot = 1),
			item_id TEXT NOT NULL,
			item_name TEXT NOT NULL,
			media_type TEXT NOT NULL,
			page_number INTEGER NOT NULL,
			total_pages INTEGER NOT NULL,
			remaining_ms INTEGER NOT NULL,
			played_through_page INTEGER NOT NULL,
			updated_at TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS app_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);
	`)
	if err != nil {
		return fmt.Errorf("初始化数据库表失败: %w", err)
	}

	if _, err := s.db.Exec(`
		INSERT OR IGNORE INTO app_settings (key, value) VALUES
			('play_mode', 'sequential'),
			('repeat_mode', 'loop'),
			('language', 'en'),
			('theme', 'light'),
			('fit_mode', ?),
			('transition', 'fade'),
			('transition_duration', '500');
	`, defaultFitMode); err != nil {
		return fmt.Errorf("initialize default app settings: %w", err)
	}

	rows, err := s.db.Query(`PRAGMA table_info(pdf_items)`)
	if err != nil {
		return fmt.Errorf("检查播放列表数据库结构失败: %w", err)
	}
	columns := make(map[string]bool)
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return fmt.Errorf("读取播放列表数据库结构失败: %w", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("读取播放列表数据库结构失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("关闭数据库结构查询失败: %w", err)
	}
	for _, migration := range []struct{ column, sql string }{
		{"rotation", `ALTER TABLE pdf_items ADD COLUMN rotation INTEGER NOT NULL DEFAULT 0`},
		{"play_count", `ALTER TABLE pdf_items ADD COLUMN play_count INTEGER NOT NULL DEFAULT 0`},
		{"fit_mode", `ALTER TABLE pdf_items ADD COLUMN fit_mode TEXT NOT NULL DEFAULT 'inherit'`},
	} {
		if columns[migration.column] {
			continue
		}
		if _, err := s.db.Exec(migration.sql); err != nil {
			return fmt.Errorf("升级播放列表数据库失败: %w", err)
		}
	}
	return nil
}

// GetPlaybackSettings 返回播放顺序、循环方式和显示模式设置。
func (s *AppService) GetPlaybackSettings() (PlaybackSettings, error) {
	settings := PlaybackSettings{
		PlayMode:           "sequential",
		RepeatMode:         "loop",
		FitMode:            defaultFitMode,
		Transition:         "fade",
		TransitionDuration: 500,
	}
	rows, err := s.db.Query(`SELECT key, value FROM app_settings WHERE key IN ('play_mode', 'repeat_mode', 'fit_mode', 'transition', 'transition_duration')`)
	if err != nil {
		return settings, err
	}
	defer rows.Close()

	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return settings, err
		}
		switch key {
		case "play_mode":
			if value == "sequential" || value == "random" {
				settings.PlayMode = value
			}
		case "repeat_mode":
			if value == "loop" || value == "once" {
				settings.RepeatMode = value
			}
		case "fit_mode":
			if validFitMode(value) {
				settings.FitMode = value
			}
		case "transition":
			if value == "none" || value == "fade" || value == "slide" || value == "zoom" {
				settings.Transition = value
			}
		case "transition_duration":
			if value == "300" || value == "500" || value == "800" {
				_, _ = fmt.Sscanf(value, "%d", &settings.TransitionDuration)
			}
		}
	}
	return settings, rows.Err()
}

// UpdatePlaybackSettings 保存全局播放方式与播放次数设置。
func (s *AppService) UpdatePlaybackSettings(playMode string, repeatMode string) error {
	if playMode != "sequential" && playMode != "random" {
		return errors.New(s.localized("不支持的播放方式", "Unsupported play order"))
	}
	if repeatMode != "loop" && repeatMode != "once" {
		return errors.New(s.localized("不支持的播放次数设置", "Unsupported repeat setting"))
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, pair := range [][2]string{
		{"play_mode", playMode},
		{"repeat_mode", repeatMode},
	} {
		if _, err := tx.Exec(`
			INSERT INTO app_settings (key, value)
			VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value
		`, pair[0], pair[1]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *AppService) UpdatePlaybackTransition(transition string, duration int) error {
	if transition != "none" && transition != "fade" && transition != "slide" && transition != "zoom" {
		return errors.New(s.localized("\u4e0d\u652f\u6301\u7684\u5207\u6362\u6548\u679c", "Unsupported transition effect"))
	}
	if duration != 300 && duration != 500 && duration != 800 {
		return errors.New(s.localized("\u4e0d\u652f\u6301\u7684\u5207\u6362\u65f6\u957f", "Unsupported transition duration"))
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, pair := range [][2]string{{"transition", transition}, {"transition_duration", strconv.Itoa(duration)}} {
		if _, err := tx.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, pair[0], pair[1]); err != nil {
			return err
		}
	}
	return tx.Commit()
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
		       timing_mode, sort_order, file_size, modified_at, rotation, play_count, fit_mode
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
			&item.SortOrder, &item.FileSize, &item.ModifiedAt, &item.Rotation, &item.PlayCount, &item.FitMode,
		); err != nil {
			return nil, err
		}
		item.Enabled = enabled == 1
		item.MediaType = mediaTypeForPath(item.Path)
		if item.MediaType == "" {
			item.MediaType = "pdf"
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// PickPDFs 使用 Windows 原生文件选择框添加一个或多个受支持的文件。
func (s *AppService) PickPDFs() ([]PDFItem, error) {
	if s.app == nil {
		return nil, errors.New(s.localized("应用尚未初始化", "The application is not initialized"))
	}
	paths, err := s.app.Dialog.OpenFile().
		SetTitle(s.localized("选择要加入播放列表的文件", "Choose files to add to the playlist")).
		AddFilter(s.localized("所有支持的文件", "All supported files"), "*.pdf;*.txt;*.png;*.jpg;*.jpeg;*.webp;*.bmp;*.gif;*.svg;*.avif").
		AddFilter(s.localized("PDF 文件", "PDF files"), "*.pdf").
		AddFilter(s.localized("纯文本文件", "Text files"), "*.txt").
		AddFilter(s.localized("常见图片文件", "Image files"), "*.png;*.jpg;*.jpeg;*.webp;*.bmp;*.gif;*.svg;*.avif").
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

// PickFolder 选择一个目录，将目录第一层中的受支持文件加入播放列表。
func (s *AppService) PickFolder() ([]PDFItem, error) {
	if s.app == nil {
		return nil, errors.New(s.localized("应用尚未初始化", "The application is not initialized"))
	}
	folder, err := s.app.Dialog.OpenFile().
		SetTitle(s.localized("选择包含播放文件的文件夹", "Choose a folder containing files to play")).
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

// ScanFolder 扫描目录第一层的受支持文件；不会递归扫描子目录。
func (s *AppService) ScanFolder(folder string) ([]PDFItem, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return nil, errors.New(s.localized("目录不能为空", "The folder path cannot be empty"))
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, fmt.Errorf(s.localized("读取目录失败: %w", "Could not read the folder: %w"), err)
	}
	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})

	paths := make([]string, 0)
	for _, entry := range entries {
		if entry.IsDir() || !isSupportedMediaPath(entry.Name()) {
			continue
		}
		paths = append(paths, filepath.Join(folder, entry.Name()))
	}
	if err := s.addPDFPaths(paths); err != nil {
		return nil, err
	}
	return s.ListPDFs()
}

// AddPDFPaths 将指定路径的受支持文件加入播放列表。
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
		if !isSupportedMediaPath(path) {
			continue
		}
		absPath, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		info, err := os.Stat(absPath)
		if err != nil {
			return fmt.Errorf(s.localized("文件不可访问 %s: %w", "Could not access file %s: %w"), absPath, err)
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
			return fmt.Errorf(s.localized("写入播放列表失败: %w", "Could not update the playlist: %w"), err)
		}
	}
	return nil
}

func (s *AppService) UpdatePDFSettings(id string, enabled bool, pageDuration int, totalDuration int, timingMode string, rotation int) error {
	if pageDuration < 1 || pageDuration > 3600 {
		return errors.New(s.localized("每页停留时间必须在 1 到 3600 秒之间", "The page duration must be between 1 and 3600 seconds"))
	}
	if totalDuration < 1 || totalDuration > 86400 {
		return errors.New(s.localized("整份文档播放时长必须在 1 到 86400 秒之间", "The total document duration must be between 1 and 86400 seconds"))
	}
	if timingMode != "page" && timingMode != "document" {
		return errors.New(s.localized("不支持的计时模式", "Unsupported timing mode"))
	}
	if rotation != 0 && rotation != 90 && rotation != 180 && rotation != 270 {
		return errors.New(s.localized("旋转角度必须为 0、90、180 或 270 度", "Rotation must be 0, 90, 180, or 270 degrees"))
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
		return errors.New(s.localized("没有找到对应的 PDF 记录", "The playlist item was not found"))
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
		return errors.New(s.localized("记录不存在或已删除", "The playlist item no longer exists"))
	}
	return nil
}

// MovePDF direction: -1 上移，1 下移。
func (s *AppService) MovePDF(id string, direction int) error {
	if direction != -1 && direction != 1 {
		return errors.New(s.localized("移动方向只能是 -1 或 1", "The move direction must be -1 or 1"))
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
		return errors.New(s.localized("记录不存在", "The playlist item was not found"))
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

// GetPDFData returns the original media bytes. Wails encodes []byte as Base64.
func (s *AppService) GetPDFData(id string) ([]byte, error) {
	var path string
	if err := s.db.QueryRow(`SELECT path FROM pdf_items WHERE id=?`, id).Scan(&path); err != nil {
		return nil, err
	}
	data, err := s.readMediaFile(path)
	if err != nil {
		return nil, fmt.Errorf(s.localized("读取文件失败: %w", "Could not read the file: %w"), err)
	}
	if len(data) == 0 {
		return nil, errors.New(s.localized("文件内容为空", "The file is empty"))
	}
	return data, nil
}

// Bound TXT reads because decoding and pagination run inside the WebView.
const maxTextFileBytes = 2 << 20

func (s *AppService) readMediaFile(path string) ([]byte, error) {
	if mediaTypeForPath(path) != "text" {
		return os.ReadFile(path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxTextFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxTextFileBytes {
		return nil, errors.New(s.localized("TXT 文件不能超过 2 MiB", "TXT files must not exceed 2 MiB"))
	}
	return data, nil
}

// GetPlaybackState 返回当前播放窗口的实时状态（供主窗口远程播控使用）。
func (s *AppService) GetPlaybackState() PlaybackState {
	s.stateLock.Lock()
	defer s.stateLock.Unlock()
	return s.playbackState
}

// ReportPlaybackState 由播放窗口上报当前播放进度与状态，并广播给主窗口。
func (s *AppService) ReportPlaybackState(session string, sequence uint64, state PlaybackState, position *PlaybackBookmark) {
	s.stateLock.Lock()
	if !s.sessionMatches(session) || sequence <= s.playbackReport {
		s.stateLock.Unlock()
		return
	}
	s.playbackReport = sequence
	s.updateBookmarkLocked(position, state.Paused, time.Now())
	if position == nil {
		// The next page hasn't finished rendering; keep the last displayed position.
		previous := s.playbackState
		state.ItemName, state.ItemIndex, state.TotalItems = previous.ItemName, previous.ItemIndex, previous.TotalItems
		state.PageNumber, state.TotalPages, state.MediaType = previous.PageNumber, previous.TotalPages, previous.MediaType
		state.SecondsLeft, state.Progress = previous.SecondsLeft, previous.Progress
	}
	state.Revision = s.playbackState.Revision + 1
	state.Active = true
	state.Remote = s.playbackState.Remote
	if state.ScreenName == "" {
		state.ScreenName = s.playbackState.ScreenName
	}
	s.playbackState = state
	s.stateLock.Unlock()

	s.publishPlaybackState(state)
}

func (s *AppService) publishPlaybackState(state PlaybackState) {
	if s.mainWindow != nil {
		s.mainWindow.DispatchWailsEvent(&application.CustomEvent{Name: "playback:state", Data: state})
	}
}

// SendPlaybackCommand 由主窗口向播放窗口发送控制指令。
func (s *AppService) SendPlaybackCommand(action string, value string) {
	if action == "exit" {
		s.ClosePlaybackWindow()
		return
	}
	if s.app != nil {
		if window, ok := s.app.Window.GetByName("pdf-playback"); ok {
			window.DispatchWailsEvent(&application.CustomEvent{Name: "playback:command", Data: PlaybackCommand{Action: action, Value: value}})
		}
	}
}

// ListScreens returns available displays for the playback destination selector.
func (s *AppService) ListScreens() ([]ScreenOption, error) {
	if s.app == nil {
		return nil, errors.New(s.localized("应用尚未初始化", "The application is not initialized"))
	}
	screens := s.app.Screen.GetAll()
	options := make([]ScreenOption, 0, len(screens))
	for _, screen := range screens {
		if screen == nil {
			continue
		}
		options = append(options, displayOption(screen))
	}
	return options, nil
}

// Display the OS resolution, not the DPI-scaled window-layout dimensions.
func displayOption(screen *application.Screen) ScreenOption {
	bounds := screen.PhysicalBounds
	if bounds.IsEmpty() {
		bounds = screen.Bounds
	}
	return ScreenOption{
		ID:        screen.ID,
		Name:      strings.TrimSpace(screen.Name),
		IsPrimary: screen.IsPrimary,
		Width:     bounds.Width,
		Height:    bounds.Height,
	}
}

// OpenPlaybackWindow opens the playback view fullscreen on the requested display.
// Use "current" to follow the active control window, or "primary" as a fallback.
func (s *AppService) OpenPlaybackWindow(screenID string) error {
	return s.openPlaybackWindow(screenID, false)
}

func (s *AppService) openPlaybackWindow(screenID string, resume bool) error {
	if s.app == nil {
		return errors.New(s.localized("应用尚未初始化", "The application is not initialized"))
	}
	s.playbackLock.Lock()
	defer s.playbackLock.Unlock()
	if resume {
		if err := s.checkResumeBookmark(); err != nil {
			return err
		}
	}

	var target *application.Screen
	switch screenID {
	case "", "current":
		if s.mainWindow != nil {
			target, _ = s.mainWindow.GetScreen()
		} else if current := s.app.Window.Current(); current != nil {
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
			return errors.New(s.localized("找不到指定显示器，请刷新显示器列表后重试", "The selected display was not found. Refresh the display list and try again"))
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
		return errors.New(s.localized("没有可用的显示器", "No display is available"))
	}

	var mainScreen *application.Screen
	if s.mainWindow != nil {
		mainScreen, _ = s.mainWindow.GetScreen()
	}
	isRemote := (mainScreen != nil && target.ID != mainScreen.ID) || (mainScreen == nil && !target.IsPrimary)
	screenName := strings.TrimSpace(target.Name)
	settings, err := s.GetPlaybackSettings()
	if err != nil {
		return err
	}

	if existing, ok := s.app.Window.GetByName("pdf-playback"); ok {
		existing.Close()
	}

	s.stateLock.Lock()
	s.flushBookmarkLocked(time.Now())
	s.playbackSession++
	s.playbackReport = 0
	s.playbackCompletion = 0
	s.playbackCheckpoint = nil
	sessionID := s.playbackSession
	initialState := PlaybackState{
		Revision:   s.playbackState.Revision + 1,
		Active:     true,
		Remote:     isRemote,
		ScreenName: screenName,
		FitMode:    settings.FitMode,
	}
	s.playbackState = initialState
	s.stateLock.Unlock()
	s.publishPlaybackState(initialState)

	playbackURL := "/?playback=1&session=" + strconv.FormatUint(sessionID, 10)
	if isRemote {
		playbackURL += "&remote=1"
	}
	if resume {
		playbackURL += "&resume=1"
	}
	windowStartState := application.WindowStateFullscreen
	placeBeforeFullscreen := runtime.GOOS == "windows"
	if placeBeforeFullscreen {
		windowStartState = application.WindowStateNormal
	}
	window := s.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "pdf-playback",
		Title:            s.localized("PDFLoopPlayer 播放", "PDFLoopPlayer Playback"),
		URL:              playbackURL,
		Width:            target.Bounds.Width,
		Height:           target.Bounds.Height,
		X:                0,
		Y:                0,
		Screen:           target,
		InitialPosition:  application.WindowXY,
		StartState:       windowStartState,
		Hidden:           placeBeforeFullscreen,
		Frameless:        true,
		BackgroundColour: application.RGBA{Red: 0, Green: 0, Blue: 0, Alpha: 255},
	})
	window.RegisterHook(events.Common.WindowClosing, func(_ *application.WindowEvent) {
		s.clearPlaybackSession(sessionID)
	})
	if placeBeforeFullscreen {
		// Wails/Windows applies StartState before positioning on options.Screen.
		// Move to the target's physical rectangle first so fullscreen reads the
		// right monitor even with mixed DPI or negative desktop coordinates.
		if !target.PhysicalBounds.IsEmpty() {
			window.SetPhysicalBounds(target.PhysicalBounds)
		}
		window.Fullscreen()
	}
	window.Show()
	return nil
}

func (s *AppService) clearPlaybackSession(sessionID uint64) {
	s.stateLock.Lock()
	if sessionID != 0 && s.playbackSession != sessionID {
		s.stateLock.Unlock()
		return
	}
	if !s.playbackState.Active {
		s.stateLock.Unlock()
		return
	}
	s.flushBookmarkLocked(time.Now())
	s.playbackCheckpoint = nil
	state := PlaybackState{Revision: s.playbackState.Revision + 1}
	s.playbackState = state
	s.stateLock.Unlock()
	s.publishPlaybackState(state)
}

// ClosePlaybackWindow closes the dedicated playback window when it is open.
func (s *AppService) ClosePlaybackWindow() {
	if s.app == nil {
		return
	}
	if window, ok := s.app.Window.GetByName("pdf-playback"); ok {
		window.Close()
	}
	s.clearPlaybackSession(0)
}
