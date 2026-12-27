package icon

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// stockMVIconSHA256 是 RPG Maker MV 部署时自带的默认 icon.png（骑士与城堡）的哈希。
// 很多 MV 游戏没有换图标，Game.exe 也是通用的 NW.js 外壳；这时要优先用 Steam 缓存里的
// 商店图标或游戏根目录自己的 exe 图标，不能直接拿这张默认图当游戏图标。
const stockMVIconSHA256 = "e1875cdc887df7d42c111fc0f013eeb9e986707a86b84114c5ac2cd6b40d6e72"

// RPGMakerIconPath 找 RPG Maker MV/MZ 游戏自己的窗口图标：package.json 里的 window.icon
// （相对 package.json 所在目录），找不到再看几个常见位置。找不到返回空。
func RPGMakerIconPath(installDir string) string {
	if installDir == "" {
		return ""
	}
	var pkgDirs []string
	for _, rel := range []string{"", "data", "www"} {
		pkgDirs = append(pkgDirs, filepath.Join(installDir, rel))
	}
	for _, pkgDir := range pkgDirs {
		data, err := os.ReadFile(filepath.Join(pkgDir, "package.json"))
		if err != nil {
			continue
		}
		var info struct {
			Window struct {
				Icon string `json:"icon"`
			} `json:"window"`
		}
		if json.Unmarshal(data, &info) != nil || strings.TrimSpace(info.Window.Icon) == "" {
			continue
		}
		p := filepath.Join(pkgDir, filepath.FromSlash(info.Window.Icon))
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	for _, rel := range []string{"icon/icon.png", "www/icon/icon.png", "data/www/icon/icon.png", "js/icon/icon.png"} {
		p := filepath.Join(installDir, filepath.FromSlash(rel))
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// IsStockRPGMakerIcon 判断图片是不是 RPG Maker MV 自带的默认图标。
func IsStockRPGMakerIcon(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == stockMVIconSHA256
}

// SaveImageToPNG 把 PNG/JPG 图标转存成 PNG。图标只是显示用的小图，不缩放。
func SaveImageToPNG(src, dest string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return err
	}
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	if err := png.Encode(out, img); err != nil {
		out.Close()
		os.Remove(dest)
		return err
	}
	return out.Close()
}

// SteamIconPath 在 Steam 的库缓存里找某款游戏的小图标（appcache\librarycache\<appid>\ 下
// 那个没有固定名字的小 jpg，或旧版的 <appid>_icon.jpg）。找不到返回空。
func SteamIconPath(steamRoot, appID string) string {
	if steamRoot == "" || appID == "" {
		return ""
	}
	base := filepath.Join(steamRoot, "appcache", "librarycache")
	for _, ext := range []string{".jpg", ".png"} {
		p := filepath.Join(base, appID+"_icon"+ext)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	dir := filepath.Join(base, appID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	type candidate struct {
		path string
		size int64
	}
	var cands []candidate
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		low := strings.ToLower(e.Name())
		if !strings.HasSuffix(low, ".jpg") && !strings.HasSuffix(low, ".jpeg") && !strings.HasSuffix(low, ".png") {
			continue
		}
		// 同一目录里还有商店页的大图：header、library_600x900、logo、hero 等，都不是小图标。
		if strings.HasPrefix(low, "library_") || strings.HasPrefix(low, "header") ||
			strings.HasPrefix(low, "logo") || strings.Contains(low, "hero") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		cands = append(cands, candidate{path: filepath.Join(dir, e.Name()), size: info.Size()})
	}
	if len(cands) == 0 {
		return ""
	}
	// 缓存里的小图标一般只有一两 KB；有多张时取最小的那张。
	sort.Slice(cands, func(i, j int) bool { return cands[i].size < cands[j].size })
	return cands[0].path
}
