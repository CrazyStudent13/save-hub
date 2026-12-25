// Package icon 从游戏的安装目录里找出主程序的 exe，并把它的图标抠出来存成 PNG。
// 提取本身只在 Windows 上支持；找主程序的逻辑是通用的。
package icon

import (
	"os"
	"path/filepath"
	"strings"
)

// MainExe 在安装目录里挑一个最像主程序的 exe：跳过卸载器、崩溃上报、运行库安装包，
// 在剩下的里面挑最大的——游戏的主程序一般就是最大的那个。顶层没有就往下一层找。
// 找不到返回空。
func MainExe(dir string) string {
	if dir == "" {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	best, bestSize := bestExe(entries, dir)
	if best != "" {
		return best
	}
	// 顶层没有 exe：下一层再找一遍（有的游戏把主程序收在 bin 这类子目录里）。
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sub, err := os.ReadDir(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		if p, size := bestExe(sub, filepath.Join(dir, e.Name())); p != "" && size > bestSize {
			best, bestSize = p, size
		}
	}
	return best
}

// bestExe 在一组目录项里挑最像主程序的 exe，返回路径和它的大小。
func bestExe(entries []os.DirEntry, dir string) (string, int64) {
	best, bestSize := "", int64(-1)
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			continue
		}
		low := strings.ToLower(e.Name())
		if strings.Contains(low, "unins") || strings.Contains(low, "crash") ||
			strings.Contains(low, "redist") || strings.Contains(low, "dxsetup") ||
			strings.Contains(low, "setup") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.Size() > bestSize {
			best, bestSize = filepath.Join(dir, e.Name()), info.Size()
		}
	}
	return best, bestSize
}
