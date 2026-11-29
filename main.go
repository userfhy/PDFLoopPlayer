package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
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
	window.Show()

	if err := app.Run(); err != nil {
		log.Fatalf("应用运行失败: %v", err)
	}
}
