package icon

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// PNG 文件签名加上第一个 IHDR 块的前 16 字节。RPG Maker MV/MZ 加密图片只加密了这 16 字节，
// 剩下的数据从偏移 32 开始与原始 PNG 完全一致。
var pngHeader16 = []byte{
	0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
}

// RPGMakerTitleLogoPath 找 RPG Maker 游戏标题画面用的 title_logo 图片，按常见部署位置搜索
// img/pictures 目录（根目录、www、data/www、data）。找不到返回空。
func RPGMakerTitleLogoPath(installDir string) string {
	if installDir == "" {
		return ""
	}
	for _, rel := range []string{"", "www", "data/www", "data"} {
		dir := filepath.Join(installDir, filepath.FromSlash(rel), "img", "pictures")
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var pngPath string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			switch strings.ToLower(e.Name()) {
			case "title_logo.rpgmvp":
				return filepath.Join(dir, e.Name())
			case "title_logo.png":
				pngPath = filepath.Join(dir, e.Name())
			}
		}
		if pngPath != "" {
			return pngPath
		}
	}
	return ""
}

// SaveRPGMakerTitleLogo 把 title_logo（支持 .rpgmvp 加密图或普通 PNG）裁掉透明边、等比缩放并居中，
// 保存为 size×size 的透明背景 PNG 图标。
func SaveRPGMakerTitleLogo(src, dest string, size int) error {
	if size <= 0 {
		return errors.New("icon size must be positive")
	}
	img, err := loadRPGMakerTitleLogo(src)
	if err != nil {
		return err
	}
	iconImg, err := fitRPGMakerTitleLogo(img, size)
	if err != nil {
		return err
	}
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	if err := png.Encode(out, iconImg); err != nil {
		out.Close()
		os.Remove(dest)
		return err
	}
	return out.Close()
}

func loadRPGMakerTitleLogo(src string) (image.Image, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(filepath.Ext(src), ".rpgmvp") || bytes.HasPrefix(data, []byte("RPGMV")) {
		if len(data) < 32 || !bytes.HasPrefix(data, []byte("RPGMV")) {
			return nil, errors.New("invalid rpgmvp image")
		}
		decrypted := make([]byte, 0, len(pngHeader16)+len(data)-32)
		decrypted = append(decrypted, pngHeader16...)
		decrypted = append(decrypted, data[32:]...)
		img, _, err := image.Decode(bytes.NewReader(decrypted))
		return img, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

func fitRPGMakerTitleLogo(img image.Image, size int) (*image.NRGBA, error) {
	b := img.Bounds()
	minX, minY := b.Max.X, b.Max.Y
	maxX, maxY := b.Min.X-1, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A <= 8 {
				continue
			}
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
	if maxX < minX || maxY < minY {
		return nil, errors.New("title logo has no visible pixels")
	}
	cw, ch := maxX-minX+1, maxY-minY+1
	crop := image.NewNRGBA(image.Rect(0, 0, cw, ch))
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			crop.SetNRGBA(x, y, color.NRGBAModel.Convert(img.At(minX+x, minY+y)).(color.NRGBA))
		}
	}

	w, h := size, size
	if cw >= ch {
		h = int(math.Round(float64(ch) * float64(size) / float64(cw)))
	} else {
		w = int(math.Round(float64(cw) * float64(size) / float64(ch)))
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if w > size {
		w = size
	}
	if h > size {
		h = size
	}
	scaled := resizeNRGBA(crop, w, h)
	canvas := image.NewNRGBA(image.Rect(0, 0, size, size))
	offX, offY := (size-w)/2, (size-h)/2
	draw.Draw(canvas, image.Rect(offX, offY, offX+w, offY+h), scaled, image.Point{}, draw.Src)
	return canvas, nil
}

// resizeNRGBA 用面积平均缩放并保留透明通道：按 alpha 预乘后加权，透明边缘不会出现黑边。
func resizeNRGBA(src *image.NRGBA, w, h int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw == w && sh == h {
		draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
		return dst
	}
	for dy := 0; dy < h; dy++ {
		sy0 := float64(dy) * float64(sh) / float64(h)
		sy1 := float64(dy+1) * float64(sh) / float64(h)
		yStart, yEnd := int(math.Floor(sy0)), int(math.Ceil(sy1))
		if yEnd > sh {
			yEnd = sh
		}
		for dx := 0; dx < w; dx++ {
			sx0 := float64(dx) * float64(sw) / float64(w)
			sx1 := float64(dx+1) * float64(sw) / float64(w)
			xStart, xEnd := int(math.Floor(sx0)), int(math.Ceil(sx1))
			if xEnd > sw {
				xEnd = sw
			}
			var r, g, b, a, total float64
			for y := yStart; y < yEnd; y++ {
				wy := math.Min(sy1, float64(y+1)) - math.Max(sy0, float64(y))
				if wy <= 0 {
					continue
				}
				for x := xStart; x < xEnd; x++ {
					wx := math.Min(sx1, float64(x+1)) - math.Max(sx0, float64(x))
					if wx <= 0 {
						continue
					}
					weight := wx * wy
					c := src.NRGBAAt(x, y)
					af := float64(c.A) / 255
					r += float64(c.R) * af * weight
					g += float64(c.G) * af * weight
					b += float64(c.B) * af * weight
					a += af * weight
					total += weight
				}
			}
			if total == 0 || a == 0 {
				continue
			}
			dst.SetNRGBA(dx, dy, color.NRGBA{
				R: clampByte(r / a),
				G: clampByte(g / a),
				B: clampByte(b / a),
				A: clampByte(a / total * 255),
			})
		}
	}
	return dst
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}
