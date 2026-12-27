package icon

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestIsVisibleIcon(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, img image.Image) string {
		t.Helper()
		path := filepath.Join(dir, name)
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		return path
	}
	blank := write("blank.png", image.NewRGBA(image.Rect(0, 0, 2, 2)))
	visible := image.NewRGBA(image.Rect(0, 0, 2, 2))
	visible.Set(0, 0, color.RGBA{R: 255, G: 100, B: 150, A: 255})
	visiblePath := write("visible.png", visible)
	corrupt := filepath.Join(dir, "corrupt.png")
	if err := os.WriteFile(corrupt, []byte("not a png"), 0o644); err != nil {
		t.Fatal(err)
	}

	if IsVisibleIcon(blank) {
		t.Error("a fully transparent icon is not visible")
	}
	if !IsVisibleIcon(visiblePath) {
		t.Error("an icon with an opaque pixel should be visible")
	}
	if IsVisibleIcon(corrupt) {
		t.Error("a corrupt cache is not a visible icon")
	}
	if IsVisibleIcon(filepath.Join(dir, "missing.png")) {
		t.Error("a missing icon is not visible")
	}
}
