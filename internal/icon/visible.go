package icon

import (
	"image/png"
	"os"
)

// IsVisibleIcon 判断保存下来的 PNG 图标里有没有不透明的像素。有的 exe 提取出来是一张
// 全透明的空白图，那个不能当成有效的缓存，下次刷新时要重取。
func IsVisibleIcon(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return false
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a != 0 {
				return true
			}
		}
	}
	return false
}
