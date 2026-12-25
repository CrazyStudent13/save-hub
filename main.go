package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/CrazyStudent13/save-hub/internal/config"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/service"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

//go:embed all:frontend/dist
var assets embed.FS

// 窗口的背景色，和界面 style.css 里的 --bg 保持一致：内容画出来之前、拉动窗口大小时露出来的是它。
var (
	lightBackground = application.NewRGB(244, 244, 244)
	darkBackground  = application.NewRGB(31, 31, 31)
)

func background(dark bool) application.RGBA {
	if dark {
		return darkBackground
	}
	return lightBackground
}

func main() {
	roots := scan.DefaultRoots()
	// 设置文件放在一个固定的地方，不跟着存档库搬。两个位置都可以用环境变量指到别处，开发和测试时隔离用。
	loc := config.Locate(roots.Local)
	dataDir, fixed := config.ResolveDataDir(roots.Local)
	// 第一次在 exe 旁边建自己的目录时，把老的默认位置里的库复制过来（老目录原样保留）。
	// 只有没用环境变量指定位置时才做，免得把真实的库带进测试沙盒。
	if os.Getenv(config.EnvConfigDir) == "" && os.Getenv(config.EnvDataDir) == "" && !fixed &&
		dataDir == config.DefaultDataDir(roots.Local) {
		config.SeedPortable(dataDir, filepath.Join(roots.Local, "SaveHub"))
	}
	svc := service.New(openStore(dataDir), roots, service.Env{
		SettingsPath:     loc.Path,
		SettingsWritable: loc.Writable,
		DataDirFixed:     fixed,
		DefaultDataDir:   config.DefaultDataDir(roots.Local),
	})

	var window *application.WebviewWindow
	app := application.New(application.Options{
		Name:        "SaveHub",
		Description: "游戏存档管理",
		Services: []application.Service{
			application.NewService(svc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		// 只开一个实例：两份程序同时写同一个存档库会出乱子。
		// 第二次启动时不另开窗口，把已经开着的那个调到前面来。
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "cn.savehub.desktop",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				window.Show()
				window.Restore()
				window.Focus()
			},
		},
	})

	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "SaveHub",
		Width:            1080,
		Height:           700,
		MinWidth:         880,
		MinHeight:        560,
		URL:              "/",
		BackgroundColour: background(svc.IsDark()),
	})

	svc.SetFolderPicker(func(title, startDir string) (string, error) {
		picker := app.Dialog.OpenFile().
			SetTitle(title).
			CanChooseDirectories(true).
			CanChooseFiles(false).
			AttachToWindow(window)
		// 不指定起始目录的话它会落在程序的当前目录，对用户来说没有意义。
		if startDir != "" {
			picker.SetDirectory(startDir)
		}
		return picker.PromptForSingleSelection()
	})
	svc.SetURLOpener(app.Browser.OpenURL)

	// 背景色跟着主题走，免得深色下窗口边缘和启动的一瞬间露出白底。
	svc.SetThemeHooks(
		func() bool { return app.Env.IsDarkMode() },
		func(dark bool) { window.SetBackgroundColour(background(dark)) },
	)
	app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		svc.SystemThemeChanged()
	})

	// 启动时先嗅探一遍，界面一出来看到的就是本机的游戏。
	if _, err := svc.Refresh(); err != nil {
		app.Logger.Error("嗅探存档目录失败", "error", err)
	}

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// openStore 打开 dataDir 下的应用存储。打不开也不拦着应用启动：原因会经由服务报给界面。
func openStore(dataDir string) *store.Store {
	st, err := store.Open(dataDir)
	if err != nil {
		return store.Broken(err)
	}
	return st
}
