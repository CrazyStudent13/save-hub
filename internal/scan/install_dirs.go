package scan

import (
	"path/filepath"
	"sort"
	"strings"
)

// installLocation 是从 Steam 清单或 GuessDirs 收来的一个游戏安装目录。
type installLocation struct {
	name, dir, appID, platform string
}

// steamAndGuessInstalls 汇总 Steam 清单和 GuessDirs 里现存的安装目录：跳过备份/下载副本，
// 按路径去重并排序。RPG Maker、Ren'Py 和通用安装目录存档都从这一份找安装位置。
func steamAndGuessInstalls(apps map[string]steamApp, guesses []DirGuess) []installLocation {
	var installs []installLocation
	seen := map[string]bool{}
	for id, app := range apps {
		if app.InstallDir == "" || isBackupLike(app.InstallDir) || !isDir(app.InstallDir) {
			continue
		}
		key := NormPath(app.InstallDir)
		if seen[key] {
			continue
		}
		seen[key] = true
		installs = append(installs, installLocation{
			name: app.Name, dir: app.InstallDir, appID: id, platform: PlatformSteam,
		})
	}
	for _, g := range guesses {
		if g.Path == "" || isBackupLike(g.Path) || !isDir(g.Path) {
			continue
		}
		key := NormPath(g.Path)
		if seen[key] {
			continue
		}
		seen[key] = true
		installs = append(installs, installLocation{
			name: cleanInstallName(filepath.Base(g.Path)), dir: g.Path, platform: PlatformFromInstallDir(g.Path),
		})
	}
	sort.Slice(installs, func(i, j int) bool { return installs[i].dir < installs[j].dir })
	return installs
}

// cleanInstallName 去掉目录名前面的「[PC]」「[PC硬盘]」这类标记，留下游戏名。
func cleanInstallName(name string) string {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "[") {
		if i := strings.Index(name, "]"); i >= 0 && i+1 < len(name) {
			name = strings.TrimSpace(name[i+1:])
		}
	}
	if name == "" {
		return "未命名游戏"
	}
	return name
}

// isBackupLike 判断目录路径像不像备份/下载副本；这类目录不当成安装的游戏。
func isBackupLike(path string) bool {
	for _, seg := range strings.FieldsFunc(strings.ToLower(path), func(r rune) bool { return r == '/' || r == '\\' }) {
		for _, mark := range []string{"backup", "备份", "download", "下载", "baidunetdisk", "网盘", "recycle"} {
			if strings.Contains(seg, mark) {
				return true
			}
		}
		switch seg {
		case "补丁", "patch", "patches", "crack", "trainer", "cheat", "修改器":
			return true
		}
	}
	return false
}
