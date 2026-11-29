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
		Description: "本地 PDF 播放列表管理器",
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
	trayMenu.Add("\u663e\u793a\u4e3b\u7a97\u53e3").OnClick(func(_ *application.Context) {
		window.Show().Focus()
	})
	trayMenu.Add("\u5f00\u59cb\u64ad\u653e").OnClick(func(_ *application.Context) {
		if err := service.OpenPlaybackWindow("primary"); err != nil {
			log.Printf("无法从托盘开始播放: %v", err)
		}
	})
	trayMenu.Add("\u6700\u5c0f\u5316\u7a97\u53e3").OnClick(func(_ *application.Context) {
		window.Minimise()
	})
	trayMenu.Add("\u9690\u85cf\u5230\u6258\u76d8").OnClick(func(_ *application.Context) {
		window.Hide()
	})
	trayMenu.AddSeparator()
	trayMenu.Add("\u9000\u51fa PDFLoopPlayer").OnClick(func(_ *application.Context) {
		quitting.Store(true)
		app.Quit()
	})

	tray := app.SystemTray.New()
	tray.SetIcon(trayIcon)
	tray.SetTooltip("PDFLoopPlayer")
	tray.SetMenu(trayMenu).AttachWindow(window)

	window.Show()

	if err := app.Run(); err != nil {
		log.Fatalf("应用运行失败: %v", err)
	}
}
