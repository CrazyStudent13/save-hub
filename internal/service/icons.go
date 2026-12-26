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
// 游戏自己记的安装目录（Steam 清单、注册表、按名字猜的），实在没有就跳过。
// 单个失败不影响别的，全部静默——图标只是锦上添花，不能因为它拖慢嗅探或者报错打扰用户。
func (s *Service) extractIcons(lib store.Library, guesses []scan.DirGuess) {
	dir := s.store.IconsDir()
	os.MkdirAll(dir, 0o755)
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

// fillInstallDirs 给还没有安装目录线索的游戏按名字在各磁盘里猜一个，记进库。
// 安装目录是「装没装」的判断和「启动」的依据：存档目录卸载后还会留着，
// 安装目录没了才是真的卸了。猜的规矩和图标一样保守——全名相等，或者唯一
// 一个名字里包含它的目录；对不上或者对上好几个都不猜，宁可没有也不给错。
func fillInstallDirs(games []store.Game, guesses []scan.DirGuess) {
	for i := range games {
		g := &games[i]
		if g.InstallDir != "" {
			continue
		}
		dir := guessInstallDir(g.Name, guesses)
		if dir == "" {
			continue
		}
		// 匹配到的可能是 Unity 的 <游戏>_Data：里面只有数据没有主程序，往上退一级。
		if strings.HasSuffix(strings.ToLower(filepath.Base(dir)), "_data") {
			dir = filepath.Dir(dir)
		}
		g.InstallDir = dir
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
