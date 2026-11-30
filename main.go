package main

import (
	"embed"
	"log"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	service, err := NewAppService()
	if err != nil {
		log.Fatalf("初始化应用服务失败: %v", err)
	}
	defer service.close()

	var window *application.WebviewWindow
	var windowMu sync.Mutex
	bringToFrontPending := false
	bringMainWindowToFront := func() {
		windowMu.Lock()
		target := window
		if target == nil {
			bringToFrontPending = true
			windowMu.Unlock()
			return
		}
		windowMu.Unlock()
		target.Show()
		target.Restore()
		target.Focus()
	}

	app := application.New(application.Options{
		Name:        "PDFLoopPlayer",
		Description: service.localized("本地文档和图片播放列表管理器", "Local document and image playlist manager"),
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.userfhy.pdfloopplayer",
			OnSecondInstanceLaunch: func(_ application.SecondInstanceData) {
				bringMainWindowToFront()
			},
		},
		Services: []application.Service{
			application.NewService(service),
		},
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(assets),
		},
	})

	service.setApplication(app)

	createdWindow := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:          "PDFLoopPlayer",
		Width:          1180,
		Height:         820,
		EnableFileDrop: true,
	})
	windowMu.Lock()
	window = createdWindow
	bringToFrontNow := bringToFrontPending
	bringToFrontPending = false
	windowMu.Unlock()
	service.setMainWindow(window)
	if bringToFrontNow {
		bringMainWindowToFront()
	}
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		paths := event.Context().DroppedFiles()
		before, err := service.ListPDFs()
		if err != nil {
			log.Printf("读取拖放前播放列表失败: %v", err)
			app.Event.Emit("media:files-dropped", map[string]any{"error": err.Error()})
			return
		}
		items, err := service.AddPDFPaths(paths)
		if err != nil {
			log.Printf("添加拖放文件失败: %v", err)
			app.Event.Emit("media:files-dropped", map[string]any{"error": err.Error()})
			return
		}
		app.Event.Emit("media:files-dropped", map[string]any{
			"added": len(items) - len(before),
			"count": len(paths),
		})
	})
	var quitting atomic.Bool
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if quitting.Load() {
			return
		}
		event.Cancel()
		window.Hide()
	})

	trayMenu := application.NewMenu()
	var updateTrayLabels []func()
	addTrayItem := func(chinese, english string, onClick func(*application.Context)) {
		item := trayMenu.Add(service.localized(chinese, english)).OnClick(onClick)
		updateTrayLabels = append(updateTrayLabels, func() {
			item.SetLabel(service.localized(chinese, english))
		})
	}
	addTrayItem("显示主窗口", "Show main window", func(_ *application.Context) {
		window.Show().Focus()
	})
	addTrayItem("开始播放", "Start playback", func(_ *application.Context) {
		if err := service.OpenPlaybackWindow("primary"); err != nil {
			log.Printf("无法从托盘开始播放: %v", err)
		}
	})
	addTrayItem("最小化窗口", "Minimize window", func(_ *application.Context) {
		window.Minimise()
	})
	addTrayItem("隐藏到托盘", "Hide to tray", func(_ *application.Context) {
		window.Hide()
	})
	trayMenu.AddSeparator()
	addTrayItem("退出 PDFLoopPlayer", "Quit PDFLoopPlayer", func(_ *application.Context) {
		quitting.Store(true)
		service.flushPlaybackBookmark()
		app.Quit()
	})

	tray := app.SystemTray.New()
	tray.SetIcon(trayIcon)
	tray.SetTooltip("PDFLoopPlayer")
	tray.SetMenu(trayMenu).AttachWindow(window)
	service.updateTrayLanguage = func() {
		application.InvokeSync(func() {
			for _, updateLabel := range updateTrayLabels {
				updateLabel()
			}
			trayMenu.Update()
		})
	}

	window.Show()

	if err := app.Run(); err != nil {
		log.Fatalf("应用运行失败: %v", err)
	}
}
