package main

import (
	"embed"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/CrazyStudent13/save-hub/internal/config"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/service"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

//go:embed all:views/dist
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
		// 种子可能带来了「库在别处」的老设置，拿它重新决定一次库的位置，本次启动就直接用对。
		dataDir, _ = config.ResolveDataDir(roots.Local)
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
			// 游戏图标在数据目录的 icons 里，文件系统路由接一层：/icons/<id>.png 直接读盘。
			Middleware: func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if !strings.HasPrefix(r.URL.Path, "/icons/") {
						next.ServeHTTP(w, r)
						return
					}
					name := strings.TrimPrefix(r.URL.Path, "/icons/")
					// 只认「16 位十六进制 + .png」，别的一律 404，免得被拼出路径穿越。
					if !isIconName(name) || svc.IconsDir() == "" {
						http.NotFound(w, r)
						return
					}
					// 每次都问当前存档库在哪：换了存放位置之后，图标要从新位置读。
					p := filepath.Join(svc.IconsDir(), name)
					if _, err := os.Stat(p); err != nil {
						http.NotFound(w, r)
						return
					}
					w.Header().Set("Content-Type", "image/png")
					http.ServeFile(w, r, p)
				})
			},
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
		Width:            1280,
		Height:           760,
		MinWidth:         960,
		MinHeight:        560,
		URL:              "/",
		BackgroundColour: background(svc.IsDark()),
		// 允许把文件从资源管理器拖进窗口。只有拖到界面上标了投放目标的元素上才会被接收，
		// 拖到别处的会被拦下，不会像浏览器那样把窗口导航到那个文件（见 views/src/App.vue）。
		EnableFileDrop: true,
	})

	// 拖进来的文件路径先到 Go，再转给界面：拖的是文件夹就直接用；拖的是单个 exe（比如游戏主程序）
	// 就换成它所在的文件夹；别的文件（txt、压缩包这类）丢掉，由界面提示只收文件夹或主程序。
	// 读不到的丢掉，重复的只留一个。
	// 拖到了哪个投放目标上一并带过去，值就是那个元素的 data-file-drop-target。
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(ev *application.WindowEvent) {
		files := []string{}
		for _, p := range ev.Context().DroppedFiles() {
			info, err := os.Stat(p)
			if err != nil {
				continue
			}
			if !info.IsDir() {
				if !strings.EqualFold(filepath.Ext(p), ".exe") {
					continue
				}
				p = filepath.Dir(p)
			}
			if !slices.Contains(files, p) {
				files = append(files, p)
			}
		}
		target := ""
		if d := ev.Context().DropTargetDetails(); d != nil {
			target = d.Attributes["data-file-drop-target"]
		}
		app.Event.Emit("savehub:file-drop", droppedFiles{Files: files, Target: target})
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
		path, err := picker.PromptForSingleSelection()
		// 用户点「取消」时它会报错，而这个错误值没有公开出来，只能看文字。按约定换成空串：
		// 取消不是出错，界面照旧什么都不显示。
		if path == "" && err != nil && strings.Contains(strings.ToLower(err.Error()), "cancel") {
			return "", nil
		}
		return path, err
	})
	svc.SetURLOpener(app.Browser.OpenURL)
	// 搬游戏本体这类长操作的进度：百分比发给界面，详情页上显示。
	svc.SetProgressEmitter(func(name string, copied, total int64) {
		if total > 0 {
			app.Event.Emit(name, int(copied*100/total))
		}
	})

	// 背景色跟着主题走，免得深色下窗口边缘和启动的一瞬间露出白底。
	svc.SetThemeHooks(
		func() bool { return app.Env.IsDarkMode() },
		func(dark bool) { window.SetBackgroundColour(background(dark)) },
	)
	app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		svc.SystemThemeChanged()
	})

	// 收拾上次残留的临时文件夹和缓存放到后台：上次可能留下很大的临时目录，窗口出来前同步清理会
	// 让窗口迟迟出不来。CleanLeftovers 内部和服务操作互斥，不会和备份、恢复、清理或换位置同时进行。
	go svc.CleanLeftovers()

	// 启动时的嗅探不放在这儿：它要把各个盘的目录翻一遍，放这儿窗口会迟迟出不来。
	// 界面出来以后由前端紧接着触发（views/src/App.vue 的 start），列表先按库里已有的显示。

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// droppedFiles 是转给界面的「刚才拖进来了什么」。
type droppedFiles struct {
	Files  []string `json:"files"`
	Target string   `json:"target"` // 拖到了哪个投放目标上；没落在目标上时为空
}

// openStore 打开 dataDir 下的应用存储。打不开也不拦着应用启动：原因会经由服务报给界面。
func openStore(dataDir string) *store.Store {
	st, err := store.Open(dataDir)
	if err != nil {
		return store.Broken(err)
	}
	return st
}

// isIconName 判断是不是合法的图标文件名：<16 位十六进制的游戏 ID>.png。
func isIconName(name string) bool {
	if !strings.HasSuffix(name, ".png") || len(name) != 16+4 {
		return false
	}
	for _, r := range name[:16] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			return false
		}
	}
	return true
}
