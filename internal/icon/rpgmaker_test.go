package icon

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writePNG(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRPGMakerIconPath(t *testing.T) {
	dir := t.TempDir()
	writeFile := func(rel, text string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// package.json 的 window.icon 相对 package.json 所在目录。
	install := filepath.Join(dir, "Game")
	writeFile("Game/package.json", `{"main":"www/index.html","window":{"icon":"www/icon/icon.png"}}`)
	writePNG(t, filepath.Join(install, "www", "icon", "icon.png"))
	if got := RPGMakerIconPath(install); got != filepath.Join(install, "www", "icon", "icon.png") {
		t.Errorf("RPGMakerIconPath = %q", got)
	}
	// 打包在 data\ 下的 MV：icon 是相对 data/package.json 的 www/icon/icon.png。
	install2 := filepath.Join(dir, "Game2")
	writeFile("Game2/data/package.json", `{"main":"www/index.html","window":{"icon":"www/icon/icon.png"}}`)
	writePNG(t, filepath.Join(install2, "data", "www", "icon", "icon.png"))
	if got := RPGMakerIconPath(install2); got != filepath.Join(install2, "data", "www", "icon", "icon.png") {
		t.Errorf("RPGMakerIconPath nested = %q", got)
	}
	if got := RPGMakerIconPath(filepath.Join(dir, "missing")); got != "" {
		t.Errorf("missing dir = %q, want empty", got)
	}
}

func TestSaveImageToPNG(t *testing.T) {
	src := filepath.Join(t.TempDir(), "icon.png")
	writePNG(t, src)
	dest := filepath.Join(t.TempDir(), "out.png")
	if err := SaveImageToPNG(src, dest); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := png.Decode(f); err != nil {
		t.Errorf("output is not a valid png: %v", err)
	}
	if err := SaveImageToPNG(filepath.Join(t.TempDir(), "nope.png"), dest); err == nil {
		t.Error("missing source should fail")
	}
}

func TestSteamIconPathPicksSmallIconJPG(t *testing.T) {
	dir := t.TempDir()
	appDir := filepath.Join(dir, "appcache", "librarycache", "12345")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name string, size int) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(appDir, name), make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("library_hero.jpg", 5000)
	write("header_schinese.jpg", 3000)
	write("logo_schinese.png", 2000)
	write("0123456789abcdef.jpg", 800)
	if got := SteamIconPath(dir, "12345"); got != filepath.Join(appDir, "0123456789abcdef.jpg") {
		t.Errorf("SteamIconPath = %q", got)
	}
	if got := SteamIconPath(dir, "99999"); got != "" {
		t.Errorf("missing app icon = %q, want empty", got)
	}
	// 旧版缓存布局 <appid>_icon.jpg 优先。
	legacy := filepath.Join(dir, "appcache", "librarycache", "555_icon.jpg")
	if err := os.WriteFile(legacy, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := SteamIconPath(dir, "555"); got != legacy {
		t.Errorf("legacy icon = %q, want %q", got, legacy)
	}
}
