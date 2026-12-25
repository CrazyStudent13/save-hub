package service

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/icon"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// iconSize 是想要的图标边长（像素）。列表里显示的是缩略图，存大图是为了以后看着清楚。
const iconSize = 256

// hasIcon 返回一款游戏有没有提取好的图标缓存。
func (s *Service) hasIcon(gameID string) bool {
	if s.store.Err() != nil {
		return false
	}
	_, err := os.Stat(filepath.Join(s.store.IconsDir(), gameID+".png"))
	return err == nil
}

// extractIcons 尽力而为地把游戏的图标提取出来缓存住。来源按顺序找：
// 游戏自己记的安装目录（Steam 清单、注册表），都没有就在各磁盘里按名字猜一个目录。
// 没有安装目录的（多数非 Steam 游戏）先放着，等哪天有了再提；单个失败不影响别的，
// 全部静默——图标只是锦上添花，不能因为它拖慢嗅探或者报错打扰用户。
func (s *Service) extractIcons(lib store.Library) {
	dir := s.store.IconsDir()
	os.MkdirAll(dir, 0o755)
	guesses := scan.GuessDirs()
	for _, g := range lib.Games {
		dest := filepath.Join(dir, g.ID+".png")
		if _, err := os.Stat(dest); err == nil {
			continue
		}
		src := g.InstallDir
		if src == "" {
			src = guessInstallDir(g.Name, guesses)
		}
		// 名字对上的目录有可能是 Unity 的 <游戏>_Data：里面只有数据没有主程序，往上退一级。
		if strings.HasSuffix(strings.ToLower(filepath.Base(src)), "_data") {
			src = filepath.Dir(src)
		}
		exe := icon.MainExe(src)
		if exe == "" && src != "" {
			// 本级没有 exe：上一级再试一把（匹配到的常是套着一层中文目录的游戏子目录）。
			exe = icon.MainExe(filepath.Dir(src))
		}
		if exe == "" {
			continue
		}
		if err := s.extractIcon(exe, dest, iconSize); err != nil {
			continue
		}
	}
}

// guessInstallDir 按名字在各磁盘的目录里猜安装位置：全名相等的优先，
// 其次是唯一一个名字里包含它的目录；对不上或者对上好几个都不猜，宁可没有图标也不给错。
func guessInstallDir(name string, guesses []scan.DirGuess) string {
	key := scan.NormName(name)
	if len(key) < 2 {
		return "" // 一两个字的名字太容易撞车
	}
	var equal, contains []string
	for _, g := range guesses {
		if g.Key == key {
			equal = append(equal, g.Path)
		} else if len(g.Key) >= len(key) && strings.Contains(g.Key, key) {
			contains = append(contains, g.Path)
		}
	}
	if len(equal) == 1 {
		return equal[0]
	}
	if len(equal) == 0 && len(contains) == 1 {
		return contains[0]
	}
	return ""
}
