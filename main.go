package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/service"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	roots := scan.DefaultRoots()
	svc := service.New(openStore(roots), roots)

	app := application.New(application.Options{
		Name:        "SaveHub",
		Description: "游戏存档管理",
		Services: []application.Service{
			application.NewService(svc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "SaveHub",
		Width:            1080,
		Height:           700,
		MinWidth:         880,
		MinHeight:        560,
		URL:              "/",
		BackgroundColour: application.NewRGB(244, 244, 244),
	})

	svc.SetFolderPicker(func() (string, error) {
		picker := app.Dialog.OpenFile().
			SetTitle("选择存档目录").
			CanChooseDirectories(true).
			CanChooseFiles(false).
			AttachToWindow(window)
		// 默认打开到「文档」。不指定的话它会落在程序的当前目录，对用户来说没有意义。
		if roots.Documents != "" {
			picker.SetDirectory(roots.Documents)
		}
		return picker.PromptForSingleSelection()
	})

	// 启动时先嗅探一遍，界面一出来看到的就是本机的游戏。
	if _, err := svc.Refresh(); err != nil {
		app.Logger.Error("嗅探存档目录失败", "error", err)
	}

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// openStore 打开应用自己的存储，默认在 Local\SaveHub。
// 环境变量 SAVEHUB_DATA_DIR 可以指到别处，开发和测试时免得碰真实数据。
// 打不开也不拦着应用启动：原因会经由服务报给界面。
func openStore(roots scan.Roots) *store.Store {
	dataDir := os.Getenv("SAVEHUB_DATA_DIR")
	if dataDir == "" {
		dataDir = filepath.Join(roots.Local, "SaveHub")
	}
	st, err := store.Open(dataDir)
	if err != nil {
		return store.Broken(err)
	}
	return st
}
