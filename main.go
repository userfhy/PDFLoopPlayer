package main

import (
	"embed"
	"log"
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

	app := application.New(application.Options{
		Name:        "PDFLoopPlayer",
		Description: "本地 PDF 播放列表管理器",
		Services: []application.Service{
			application.NewService(service),
		},
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(assets),
		},
	})

	service.setApplication(app)

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "PDFLoopPlayer",
		Width:  1180,
		Height: 820,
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
