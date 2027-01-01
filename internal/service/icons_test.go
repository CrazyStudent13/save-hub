package service

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/icon"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

func writeTestIconPNG(path string, visible bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if visible {
		img.Set(0, 0, color.RGBA{R: 255, G: 120, B: 180, A: 255})
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	err = png.Encode(f, img)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func TestRefreshExtractsIconsForGamesWithInstallDirs(t *testing.T) {
	f := newFixture(t)
	// 安装目录里放一个 exe：正常情况下 Steam 清单或者注册表会先把安装目录补上。
	install := filepath.Join(f.home, "install", "quest")
	f.write(filepath.Join(install, "quest.exe"), "fake exe")
	// 主程序挑的是最大的那个 exe；再放个小的卸载器确认被跳过。
	f.write(filepath.Join(install, "unins000.exe"), "tiny")

	g, err := f.svc.store.AddGame(store.Game{
		Name:       "Sample Quest",
		Path:       filepath.Join(f.home, "saves", "quest"),
		InstallDir: install,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(g.Path, "slot1.dat"), "v1")

	var gotExe, gotDest string
	var gotSize int
	f.svc.extractIcon = func(exe, dest string, size int) error {
		gotExe, gotDest, gotSize = exe, dest, size
		return writeTestIconPNG(dest, true) // 假装提取成功
	}
	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}

	// 主程序挑了 quest.exe（卸载器被跳过），提取的尺寸是预定的大小。
	if !strings.HasSuffix(filepath.ToSlash(gotExe), "quest.exe") {
		t.Errorf("extracted from %q, want the main exe", gotExe)
	}
	if gotSize != iconSize {
		t.Errorf("icon size = %d, want %d", gotSize, iconSize)
	}
	want := filepath.Join(f.svc.store.IconsDir(), g.ID+".png")
	if gotDest != want {
		t.Errorf("dest = %q, want %q", gotDest, want)
	}

	// 列表里带上了图标的地址。
	view := f.get(g.ID)
	if view.IconURL != "/icons/"+g.ID+".png" {
		t.Errorf("iconUrl = %q, want the icon route", view.IconURL)
	}

	// 第二次刷新有缓存了，不再提取。
	gotExe = ""
	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	if gotExe != "" {
		t.Error("a cached icon should not be extracted again")
	}

	// 没有安装目录的游戏没有图标地址，界面显示占位符。
	other := f.add(f.newSaveDir("Sample Racing", "v1"))
	if got := f.get(other.ID); got.IconURL != "" {
		t.Errorf("iconUrl = %q, want empty for a game without an install dir", got.IconURL)
	}
}

// 全透明的空白缓存不能一直占着；下次刷新要重新提取。
func TestRefreshReplacesBlankIconCache(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "install", "quest")
	f.write(filepath.Join(install, "quest.exe"), "fake exe")
	g, err := f.svc.store.AddGame(store.Game{
		Name:       "Sample Quest",
		Path:       filepath.Join(f.home, "saves", "quest"),
		InstallDir: install,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(g.Path, "slot1.dat"), "v1")
	dest := filepath.Join(f.svc.store.IconsDir(), g.ID+".png")
	if err := writeTestIconPNG(dest, false); err != nil {
		t.Fatal(err)
	}

	calls := 0
	f.svc.extractIcon = func(exe, dest string, size int) error {
		calls++
		return writeTestIconPNG(dest, true)
	}
	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("extract calls = %d, want 1 for a blank cached icon", calls)
	}
	if !icon.IsVisibleIcon(dest) {
		t.Error("the cached icon should be visible after re-extraction")
	}
	if got := f.get(g.ID); got.IconURL == "" {
		t.Error("iconUrl should be set once a visible icon is extracted")
	}

	// 可见的缓存之后就复用，不再提取。
	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Errorf("extract calls = %d after a visible cache exists, want 1", calls)
	}
}

// 空白缓存重提也失败时，把空白文件删掉，界面上显示占位符而不是一张白图。
func TestBlankIconCacheRemovedWhenExtractionFails(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "install", "quest")
	f.write(filepath.Join(install, "quest.exe"), "fake exe")
	g, err := f.svc.store.AddGame(store.Game{
		Name:       "Sample Quest",
		Path:       filepath.Join(f.home, "saves", "quest"),
		InstallDir: install,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(g.Path, "slot1.dat"), "v1")
	dest := filepath.Join(f.svc.store.IconsDir(), g.ID+".png")
	if err := writeTestIconPNG(dest, false); err != nil {
		t.Fatal(err)
	}
	f.svc.extractIcon = func(string, string, int) error { return os.ErrPermission }
	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Errorf("blank cached icon should be removed, stat err = %v", err)
	}
	if got := f.get(g.ID); got.IconURL != "" {
		t.Errorf("iconUrl = %q, want empty when extraction failed", got.IconURL)
	}
}

// RPG Maker 游戏没换窗口图标时，用游戏目录里的 title_logo 当自定义图标，不退回默认骑士或通用 exe 图标。
func TestRPGMakerTitleLogoUsedAsIcon(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "install", "revantia")
	logo := filepath.Join(install, "www", "img", "pictures", "title_logo.png")
	if err := writeTestIconPNG(logo, true); err != nil {
		t.Fatal(err)
	}
	g, err := f.svc.store.AddGame(store.Game{
		Name:       "PleaseSubscribe",
		Path:       filepath.Join(f.home, "saves", "revantia"),
		InstallDir: install,
		Kind:       scan.KindRPGMaker,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(g.Path, "file1.rpgsave"), "v1")

	called := false
	f.svc.extractIcon = func(exe, dest string, size int) error {
		called = true
		return writeTestIconPNG(dest, true)
	}
	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Error("title logo should be preferred over exe icon extraction")
	}
	dest := filepath.Join(f.svc.store.IconsDir(), g.ID+".png")
	if !icon.IsVisibleIcon(dest) {
		t.Error("title logo icon should be written and visible")
	}
	if got := f.get(g.ID); got.IconURL != "/icons/"+g.ID+".png" {
		t.Errorf("iconUrl = %q, want the icon route", got.IconURL)
	}
}

func TestIconExtractionFailuresAreSilent(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "install", "quest")
	f.write(filepath.Join(install, "quest.exe"), "fake exe")
	g, err := f.svc.store.AddGame(store.Game{
		Name:       "Sample Quest",
		Path:       filepath.Join(f.home, "saves", "quest"),
		InstallDir: install,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(g.Path, "slot1.dat"), "v1")

	// 提取失败：刷新照常成功，界面拿不到图标地址而已。
	f.svc.extractIcon = func(exe, dest string, size int) error {
		return os.ErrPermission
	}
	if _, err := f.svc.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if got := f.get(g.ID); got.IconURL != "" {
		t.Errorf("iconUrl = %q, want empty when extraction failed", got.IconURL)
	}
}

func TestMainExeSkipsInstallersAndPicksTheLargest(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, size int) {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := icon.MainExe(dir); got != "" {
		t.Errorf("MainExe on an empty dir = %q", got)
	}
	write("unins000.exe", 10)
	write("redist.exe", 20)
	write("Quest.exe", 100)
	write("patcher.exe", 200)
	if got := icon.MainExe(dir); got != filepath.Join(dir, "patcher.exe") {
		t.Errorf("MainExe = %q, want the largest non-installer exe", got)
	}
	if got := icon.MainExe(""); got != "" {
		t.Errorf("MainExe(\"\") = %q, want empty", got)
	}

	// 顶层没有 exe：下一层里找。
	nested := filepath.Join(t.TempDir(), "game")
	if err := os.MkdirAll(filepath.Join(nested, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "bin", "real.exe"), []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := icon.MainExe(nested); got != filepath.Join(nested, "bin", "real.exe") {
		t.Errorf("MainExe = %q, want the exe in the subdirectory", got)
	}
}

// 图标路由每次都问当前存档库在哪：换了存放位置之后图标要从新位置读；库打不开时给空串。
func TestIconsDirFollowsTheStore(t *testing.T) {
	f := newFixture(t)
	if got := f.svc.IconsDir(); got != f.svc.store.IconsDir() {
		t.Errorf("IconsDir() = %q, want %q", got, f.svc.store.IconsDir())
	}
	target := filepath.Join(f.home, "elsewhere", "SaveHub")
	if _, err := f.svc.ChangeDataDir(target, ModeSwitch); err != nil {
		t.Fatal(err)
	}
	if got := f.svc.IconsDir(); got != filepath.Join(target, "icons") {
		t.Errorf("IconsDir() after switching = %q, want it under %s", got, target)
	}
	f.svc.store.Adopt(store.Broken(errors.New("disk on fire")))
	if got := f.svc.IconsDir(); got != "" {
		t.Errorf("IconsDir() on a broken store = %q, want an empty string", got)
	}
}
