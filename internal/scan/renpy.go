package scan

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// maxRenpyCompareSize 是比对两份存档时愿意读的最大文件。Ren'Py 存档一般只有几百 KB。
const maxRenpyCompareSize = 16 << 20

// renpyInstall 是磁盘上找到的一个 Ren'Py 安装。
type renpyInstall struct {
	name, dir, appID, platform string
}

// renpyInstallCandidates 在 Steam 清单和 GuessDirs 的安装目录里找 Ren'Py 游戏。
//
// Ren'Py 会把同一份存档同时写进 %APPDATA%\RenPy\<save_directory> 和游戏目录的
// game\saves。AppData 那一份已经由 renpy() 扫到；这里按存档内容把安装目录接到那条候选上，
// 不新增重复条目，也让详情页能启动它。找不到对应的 AppData 条目时才用 game\saves 当存档目录。
func renpyInstallCandidates(existing []Candidate, apps map[string]steamApp, guesses []DirGuess) []Candidate {
	seen := map[string]bool{}
	var installs []renpyInstall
	for id, app := range apps {
		if app.InstallDir == "" || isBackupLike(app.InstallDir) || !isDir(app.InstallDir) {
			continue
		}
		key := NormPath(app.InstallDir)
		if seen[key] {
			continue
		}
		seen[key] = true
		installs = append(installs, renpyInstall{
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
		installs = append(installs, renpyInstall{
			name: cleanRPGName(filepath.Base(g.Path)), dir: g.Path, platform: PlatformFromInstallDir(g.Path),
		})
	}
	sort.Slice(installs, func(i, j int) bool { return installs[i].dir < installs[j].dir })

	linked := map[string]bool{}
	for _, c := range existing {
		if c.InstallDir != "" {
			linked[NormPath(c.InstallDir)] = true
		}
	}

	var out []Candidate
	for _, in := range installs {
		key := NormPath(in.dir)
		if linked[key] || !isRenpyInstall(in.dir) {
			continue
		}
		localSaves := filepath.Join(in.dir, "game", "saves")
		if !HasSaves(localSaves) {
			continue
		}
		launchers := renpyLauncherExes(in.dir)
		if len(launchers) == 0 {
			continue
		}
		name := in.name
		if name == "" {
			name = cleanRPGName(filepath.Base(in.dir))
		}

		match := -1
		for i := range existing {
			c := &existing[i]
			if c.Kind != "renpy" || c.InstallDir != "" {
				continue
			}
			if sameRenpySaves(c.Path, localSaves) {
				match = i
				break
			}
		}
		if match >= 0 {
			c := &existing[match]
			if name != "" && name != c.Name {
				c.RenameFrom = c.Name
				c.Name = name
			}
			c.InstallDir = in.dir
			c.InstallExes = ExesIn(in.dir)
			c.ExeNames = union(c.ExeNames, launchers)
			c.Trusted = true
			if c.SteamAppID == "" {
				c.SteamAppID = in.appID
			}
			if c.Platform == "" {
				c.Platform = in.platform
			}
			linked[key] = true
			continue
		}
		out = append(out, Candidate{
			Name:        name,
			Path:        localSaves,
			Kind:        "renpy",
			Trusted:     true,
			ExeNames:    launchers,
			InstallDir:  in.dir,
			InstallExes: ExesIn(in.dir),
			SteamAppID:  in.appID,
			Platform:    in.platform,
		})
		linked[key] = true
	}
	return out
}

// isRenpyInstall 判断目录是不是一个 Ren'Py 游戏安装目录。光有 renpy 和 game 两个目录
// 还不够：Ren'Py SDK 也有这两个名字，要有运行时文件才算。
func isRenpyInstall(dir string) bool {
	renpyDir := filepath.Join(dir, "renpy")
	if !isDir(renpyDir) || !isDir(filepath.Join(dir, "game")) {
		return false
	}
	return fileExists(filepath.Join(renpyDir, "bootstrap.py")) || isDir(filepath.Join(renpyDir, "common"))
}

// renpyLauncherExes 返回安装目录顶层的游戏 exe，跳过安装器、卸载器和崩溃上报器。
func renpyLauncherExes(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			continue
		}
		low := strings.ToLower(e.Name())
		if strings.Contains(low, "unins") || strings.Contains(low, "crash") ||
			strings.Contains(low, "setup") || strings.Contains(low, "redist") {
			continue
		}
		names = append(names, low)
	}
	sort.Strings(names)
	return names
}

// sameRenpySaves 判断两个 Ren'Py 存档目录里有没有同名且内容相同的存档文件。
// Ren'Py 会把同一份存档写进两处，内容相同的才认作同一款游戏；不同游戏都可能
// 有 1-1-LT1.save 这种通用文件名，不能只看名字。
func sameRenpySaves(a, b string) bool {
	if a == "" || b == "" || NormPath(a) == NormPath(b) {
		return false
	}
	entries, err := os.ReadDir(a)
	if err != nil {
		return false
	}
	checked := 0
	for _, e := range entries {
		if checked >= 3 {
			break
		}
		if e.IsDir() {
			continue
		}
		low := strings.ToLower(e.Name())
		if low != "persistent" && !strings.HasSuffix(low, ".save") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxRenpyCompareSize {
			continue
		}
		other, err := os.Stat(filepath.Join(b, e.Name()))
		if err != nil || !other.Mode().IsRegular() || other.Size() != info.Size() {
			continue
		}
		checked++
		x, err := os.ReadFile(filepath.Join(a, e.Name()))
		if err != nil {
			continue
		}
		y, err := os.ReadFile(filepath.Join(b, e.Name()))
		if err != nil {
			continue
		}
		if bytes.Equal(x, y) {
			return true
		}
	}
	return false
}
