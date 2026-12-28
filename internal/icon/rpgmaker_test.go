package icon

import (
	"bytes"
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

func writeTitleLogoFile(t *testing.T, path string, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func pngBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func wrapRPGMVP(pngData []byte) []byte {
	out := make([]byte, 32+len(pngData)-16)
	copy(out, []byte("RPGMV\x00\x00\x00\x00\x03\x01\x00\x00\x00\x00\x00\x00"))
	for i := 16; i < 32; i++ {
		out[i] = byte(i)
	}
	copy(out[32:], pngData[16:])
	return out
}

func readTestPNG(t *testing.T, path string) image.Image {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return img
}

func visibleBounds(img image.Image) (minX, minY, maxX, maxY int, ok bool) {
	b := img.Bounds()
	minX, minY = b.Max.X, b.Max.Y
	maxX, maxY = b.Min.X-1, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A <= 8 {
				continue
			}
			ok = true
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	return
}

func TestRPGMakerTitleLogoPath(t *testing.T) {
	dir := t.TempDir()
	www := writeTitleLogoFile(t, filepath.Join(dir, "Game", "www", "img", "pictures", "Title_Logo.RPGMVP"), []byte("x"))
	if got := RPGMakerTitleLogoPath(filepath.Join(dir, "Game")); got != www {
		t.Errorf("www title logo = %q, want %q", got, www)
	}
	root := writeTitleLogoFile(t, filepath.Join(dir, "Game2", "img", "pictures", "title_logo.PNG"), []byte("x"))
	if got := RPGMakerTitleLogoPath(filepath.Join(dir, "Game2")); got != root {
		t.Errorf("root title logo = %q, want %q", got, root)
	}
	// 同一目录同时有加密图和 PNG 时优先加密图。
	nested := writeTitleLogoFile(t, filepath.Join(dir, "Game3", "data", "www", "img", "pictures", "title_logo.rpgmvp"), []byte("x"))
	writeTitleLogoFile(t, filepath.Join(dir, "Game3", "data", "www", "img", "pictures", "title_logo.png"), []byte("x"))
	if got := RPGMakerTitleLogoPath(filepath.Join(dir, "Game3")); got != nested {
		t.Errorf("nested title logo = %q, want %q", got, nested)
	}
	if got := RPGMakerTitleLogoPath(filepath.Join(dir, "missing")); got != "" {
		t.Errorf("missing dir = %q, want empty", got)
	}
}

func TestSaveRPGMakerTitleLogoFromRPGMVP(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	for y := 5; y < 15; y++ {
		for x := 10; x < 30; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 255, G: 120, B: 180, A: 255})
		}
	}
	dir := t.TempDir()
	srcPath := writeTitleLogoFile(t, filepath.Join(dir, "title_logo.rpgmvp"), wrapRPGMVP(pngBytes(t, src)))
	dest := filepath.Join(dir, "icon.png")
	if err := SaveRPGMakerTitleLogo(srcPath, dest, 32); err != nil {
		t.Fatal(err)
	}
	got := readTestPNG(t, dest)
	if b := got.Bounds(); b.Dx() != 32 || b.Dy() != 32 {
		t.Fatalf("output bounds = %v, want 32x32", b)
	}
	minX, minY, maxX, maxY, ok := visibleBounds(got)
	if !ok || minX != 0 || maxX != 31 || minY != 8 || maxY != 23 {
		t.Errorf("visible bounds = (%d,%d)-(%d,%d) ok=%v, want (0,8)-(31,23)", minX, minY, maxX, maxY, ok)
	}
	if _, _, _, a := got.At(0, 0).RGBA(); a != 0 {
		t.Errorf("corner alpha = %d, want 0", a)
	}
	c := color.NRGBAModel.Convert(got.At(16, 16)).(color.NRGBA)
	if c.A < 250 || c.R < 253 || c.G < 118 || c.G > 122 || c.B < 178 || c.B > 182 {
		t.Errorf("center pixel = %+v, want opaque (255,120,180)", c)
	}
}

func TestSaveRPGMakerTitleLogoPlainPNGAndTransparent(t *testing.T) {
	dir := t.TempDir()
	src := image.NewNRGBA(image.Rect(0, 0, 10, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 10; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 200, G: 40, B: 80, A: 255})
		}
	}
	srcPath := writeTitleLogoFile(t, filepath.Join(dir, "title_logo.png"), pngBytes(t, src))
	dest := filepath.Join(dir, "icon.png")
	if err := SaveRPGMakerTitleLogo(srcPath, dest, 32); err != nil {
		t.Fatal(err)
	}
	got := readTestPNG(t, dest)
	minX, minY, maxX, maxY, ok := visibleBounds(got)
	if !ok || minX != 8 || maxX != 23 || minY != 0 || maxY != 31 {
		t.Errorf("visible bounds = (%d,%d)-(%d,%d) ok=%v, want (8,0)-(23,31)", minX, minY, maxX, maxY, ok)
	}

	transparent := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	srcPath = writeTitleLogoFile(t, filepath.Join(dir, "empty.png"), pngBytes(t, transparent))
	dest2 := filepath.Join(dir, "empty-icon.png")
	if err := SaveRPGMakerTitleLogo(srcPath, dest2, 32); err == nil {
		t.Error("fully transparent logo should fail")
	}
	if _, err := os.Stat(dest2); !os.IsNotExist(err) {
		t.Errorf("failed conversion should not leave output, stat err = %v", err)
	}
}
