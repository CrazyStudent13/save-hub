package service

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/icon"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// iconSize 是想要的图标边长（像素）。列表里显示的是缩略图，存大图是为了以后看着清楚。
const iconSize = 256

// IconsDir 返回游戏图标缓存现在所在的目录，给 main.go 的图标路由读文件用。
// 每次都问一遍：换了存放位置之后，图标要从新位置读，而不是启动时的那个目录。库打不开时返回空串。
//
//wails:ignore
func (s *Service) IconsDir() string {
	if s.store.Err() != nil {
		return ""
	}
	return s.store.IconsDir()
}

// hasIcon 返回一款游戏有没有提取好的图标缓存。
func (s *Service) hasIcon(gameID string) bool {
	if s.store.Err() != nil {
		return false
	}
	_, err := os.Stat(filepath.Join(s.store.IconsDir(), gameID+".png"))
	return err == nil
}

// gameIconFile 返回可上传的本地图标文件：优先用界面显示的那份缓存，没有时再看 Steam 商店缓存。
func (s *Service) gameIconFile(g store.Game) string {
	if g.ID != "" && s.hasIcon(g.ID) {
		return filepath.Join(s.store.IconsDir(), g.ID+".png")
	}
	return s.steamAppIconFile(g.SteamAppID)
}

// steamAppIconFile 按 Steam AppID 找本机已有的小图标（jpg 或 png）。
func (s *Service) steamAppIconFile(appID string) string {
	appID = strings.TrimSpace(appID)
	if appID == "" {
		return ""
	}
	p := icon.SteamIconPath(s.roots.Steam, appID)
	if p == "" {
		return ""
	}
	if info, err := os.Stat(p); err != nil || info.IsDir() || info.Size() == 0 {
		return ""
	}
	return p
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
			visible := icon.IsVisibleIcon(dest)
			if g.Kind != scan.KindRPGMaker && visible {
				continue
			}
			if !visible {
				// 全透明或损坏的缓存删掉重提；这次再提不出来就别留一张空白图在界面上。
				os.Remove(dest)
			}
		}
		src := g.InstallDir
		if src == "" {
			src = guessInstallDir(g.Name, guesses)
		}
		// 名字对上的目录有可能是 Unity 的 <游戏>_Data：里面只有数据没有主程序，往上退一级。
		if strings.HasSuffix(strings.ToLower(filepath.Base(src)), "_data") {
			src = filepath.Dir(src)
		}
		if g.Kind == scan.KindRPGMaker {
			// 1) 游戏自己换过的图标（MV/MZ 的 package.json window.icon；Tunnel、绯月这类）；
			//    默认的 RPG Maker 骑士图标要跳过。
			localIcon := icon.RPGMakerIconPath(src)
			if localIcon != "" && !icon.IsStockRPGMakerIcon(localIcon) && icon.SaveImageToPNG(localIcon, dest) == nil {
				continue
			}
			// 2) Steam 商店缓存里的小图标（Detective Girl、Miss Lisette 等装的是默认 Game.exe）。
			if p := icon.SteamIconPath(s.roots.Steam, g.SteamAppID); p != "" && icon.SaveImageToPNG(p, dest) == nil {
				continue
			}
			// 3) 游戏自己的标题 logo（PleaseSubscribe 这类没换窗口图标、默认是骑士图的）。
			if p := icon.RPGMakerTitleLogoPath(src); p != "" && icon.SaveRPGMakerTitleLogo(p, dest, iconSize) == nil {
				continue
			}
			// 4) 游戏目录里的 exe 图标（比如一次性交易大师的启动器图标）。
			exe := icon.MainExe(src)
			if exe == "" && src != "" {
				exe = icon.MainExe(filepath.Dir(src))
			}
			if exe != "" && s.extractIcon(exe, dest, iconSize) == nil {
				continue
			}
			// 5) 实在没有别的来源，再退回自带的 icon.png。
			if localIcon != "" && icon.SaveImageToPNG(localIcon, dest) == nil {
				continue
			}
			continue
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

// fillInstallDirs 给还没有安装目录线索的游戏补上安装目录，记进库。
// 安装目录是「装没装」的判断和「启动」的依据：存档目录卸载后还会留着，
// 安装目录没了才是真的卸了。存档目录自己就是游戏文件夹的不用猜，它就是安装目录
// （见 isGameFolder）；其余的按名字在各磁盘里猜，规矩和图标一样保守——全名相等，或者唯一
// 一个名字里包含它的目录；对不上或者对上好几个都不猜，宁可没有也不给错。
func fillInstallDirs(games []store.Game, guesses []scan.DirGuess) {
	for i := range games {
		g := &games[i]
		if g.InstallDir != "" {
			continue
		}
		if dir := gameFolderAmong(g.SavePaths()); dir != "" {
			g.InstallDir = dir
			for _, exe := range scan.ExesIn(dir) {
				if !slices.Contains(g.InstallExes, exe) {
					g.InstallExes = append(g.InstallExes, exe)
				}
			}
			continue
		}
		dir := guessInstallDirFull(g.Name, guesses)
		if dir == "" {
			continue
		}
		g.InstallDir = dir
	}
}

// guessInstallDirFull 先按目录名猜，猜不到再按安装目录顶层 exe 的名字猜；如果匹配到的是
// Unity 的 <游戏>_Data（里面只有数据没有主程序），往上退一级到游戏目录。
func guessInstallDirFull(name string, guesses []scan.DirGuess) string {
	dir := guessInstallDir(name, guesses)
	if dir == "" {
		dir = guessInstallDirByExe(name, guesses)
	}
	if dir == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(filepath.Base(dir)), "_data") {
		dir = filepath.Dir(dir)
	}
	return dir
}

// guessInstallDir 按名字在各磁盘的目录里猜安装位置：全名相等的优先，
// 其次是唯一一个名字里包含它的目录；对不上或者对上好几个都不猜，宁可没有图标也不给错。
// 名字太短（少于 4 个字符）时只认全名相等，避免 b1 这类短名字撞进 GUID 之类的长目录名。
func guessInstallDir(name string, guesses []scan.DirGuess) string {
	key := scan.NormName(name)
	if len(key) < 2 {
		return "" // 一两个字的名字太容易撞车
	}
	var equal, contains []string
	for _, g := range guesses {
		if g.Key == key {
			equal = append(equal, g.Path)
		} else if len(key) >= 4 && len(g.Key) >= len(key) && strings.Contains(g.Key, key) {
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

// guessInstallDirByExe 按主程序名猜安装目录。有些游戏的存档目录名和安装目录名完全不同
// （文档里是英文标题，安装目录是中文译名或一层「游戏启动在这里面」），但 exe 通常和游戏名
// 对得上。只认唯一的包含关系，名字太短或者 exe 名太通用的不猜。
func guessInstallDirByExe(name string, guesses []scan.DirGuess) string {
	key := scan.NormName(name)
	if len([]rune(key)) < 4 {
		return ""
	}
	var hits []string
	seen := map[string]bool{}
	for _, g := range guesses {
		if g.Path == "" {
			continue
		}
		matched := false
		for _, exe := range g.Exes {
			e := scan.NormName(exe)
			if len([]rune(e)) < 5 || genericExeStem(e) {
				continue
			}
			if e == key || strings.Contains(key, e) || strings.Contains(e, key) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		p := strings.ToLower(filepath.Clean(g.Path))
		if !seen[p] {
			seen[p] = true
			hits = append(hits, g.Path)
		}
	}
	if len(hits) == 1 {
		return hits[0]
	}
	return ""
}

// genericExeStem 是很多程序都会用的 exe 名，不能拿来把游戏名和安装目录对上。
func genericExeStem(s string) bool {
	switch s {
	case "game", "launcher", "launch", "start", "play", "client", "server", "app", "main", "run",
		"setup", "install", "uninstall", "update", "updater", "config", "settings",
		"dxsetup", "bootstrap", "engine", "helper", "loader":
		return true
	}
	return strings.Contains(s, "unins") || strings.Contains(s, "setup") ||
		strings.Contains(s, "crash") || strings.Contains(s, "redist")
}
