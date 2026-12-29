package scan

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// steamApp 是一款装在本机的 Steam 游戏。
type steamApp struct {
	Name       string
	Folder     string // 清单里的 installdir，常和商店名不同（葬花·暗黑桃花源 的安装目录是 葬花）
	InstallDir string // 没装在本机时为空
}

// SteamInstalledApp 是本机 Steam 清单里记录的一款已安装游戏。
type SteamInstalledApp struct {
	AppID      string
	Name       string
	Folder     string
	InstallDir string
}

// InstalledSteamApps 读出本机所有 Steam 库目录清单里记录的游戏，按 AppID 排序。
func InstalledSteamApps(root string) []SteamInstalledApp {
	apps := loadSteam(root)
	out := make([]SteamInstalledApp, 0, len(apps))
	for id, app := range apps {
		out = append(out, SteamInstalledApp{
			AppID:      id,
			Name:       app.Name,
			Folder:     app.Folder,
			InstallDir: app.InstallDir,
		})
	}
	slices.SortFunc(out, func(a, b SteamInstalledApp) int {
		ai, aErr := strconv.Atoi(a.AppID)
		bi, bErr := strconv.Atoi(b.AppID)
		if aErr == nil && bErr == nil {
			return ai - bi
		}
		if aErr != nil && bErr != nil {
			return strings.Compare(a.AppID, b.AppID)
		}
		if aErr != nil {
			return 1
		}
		return -1
	})
	return out
}

// loadSteam 读各个 Steam 库的安装清单，返回 appid → 游戏。root 为空或读不了就返回 nil。
func loadSteam(root string) map[string]steamApp {
	if root == "" {
		return nil
	}
	apps := map[string]steamApp{}
	for _, lib := range steamLibraries(root) {
		manifests, _ := filepath.Glob(filepath.Join(lib, "steamapps", "appmanifest_*.acf"))
		for _, manifest := range manifests {
			data, err := os.ReadFile(manifest)
			if err != nil {
				continue
			}
			kv, err := parseVDF(data)
			if err != nil {
				continue
			}
			app := steamApp{Name: kv["AppState/name"]}
			id := kv["AppState/appid"]
			if id == "" {
				id = strings.TrimSuffix(strings.TrimPrefix(filepath.Base(manifest), "appmanifest_"), ".acf")
			}
			if dir := kv["AppState/installdir"]; dir != "" {
				app.Folder = filepath.Base(dir)
				if install := filepath.Join(lib, "steamapps", "common", dir); isDir(install) {
					app.InstallDir = install
				}
			}
			if id != "" && app.Name != "" {
				apps[id] = app
			}
		}
	}
	return apps
}

// steamLibraries 返回 Steam 的各个库目录，第一个是安装目录本身。
func steamLibraries(root string) []string {
	libs := []string{root}
	data, err := os.ReadFile(filepath.Join(root, "steamapps", "libraryfolders.vdf"))
	if err != nil {
		return libs
	}
	kv, err := parseVDF(data)
	if err != nil {
		return libs
	}
	// 键形如 libraryfolders/1/path，按编号排。
	paths := map[int]string{}
	for key, path := range kv {
		parts := strings.Split(key, "/")
		if len(parts) != 3 || parts[0] != "libraryfolders" || parts[2] != "path" {
			continue
		}
		if no, err := strconv.Atoi(parts[1]); err == nil {
			paths[no] = path
		}
	}
	for no := 0; no < len(paths); no++ {
		path, ok := paths[no]
		if !ok || !isDir(path) || NormPath(path) == NormPath(root) {
			continue
		}
		libs = append(libs, path)
	}
	return libs
}

// attachSteam 用 Steam 的安装清单给候选补上 AppID、安装目录和进程名。
// 商店名或安装目录名规范化后完全一样才算同一款游戏——不做模糊匹配，
// 免得「X」认下「X 续作」，把别的游戏的安装目录安过来。两种名字都对不上就不认。
func attachSteam(cands []Candidate, apps map[string]steamApp) {
	if len(apps) == 0 {
		return
	}
	byName := map[string]string{}   // 规范化的商店名 → appid
	byFolder := map[string]string{} // 规范化的 installdir → appid
	for id, app := range apps {
		if name := normName(app.Name); name != "" {
			if old, seen := byName[name]; !seen || betterPick(app, apps[old], id, old) {
				byName[name] = id
			}
		}
		if folder := normName(app.Folder); folder != "" {
			if old, seen := byFolder[folder]; !seen || betterPick(app, apps[old], id, old) {
				byFolder[folder] = id
			}
		}
	}
	for i := range cands {
		c := &cands[i]
		if c.SteamAppID == "" {
			key := normName(c.Name)
			if id, ok := byName[key]; ok {
				c.SteamAppID = id
			} else if id, ok := byFolder[key]; ok {
				c.SteamAppID = id
			}
		}
		if c.InstallDir == "" {
			c.InstallDir = apps[c.SteamAppID].InstallDir
		}
		// 清单里有这个 AppID，说明它是装在 Steam 库里的（不是只靠预设带上的 AppID）。
		if c.Platform == "" && c.SteamAppID != "" {
			if _, ok := apps[c.SteamAppID]; ok {
				c.Platform = PlatformSteam
			}
		}
		c.InstallExes = union(c.InstallExes, ExesIn(c.InstallDir))
	}
}

// betterPick 在同名的好几款里挑：装了本机的优先，好拿到安装目录；否则 appid 小的在前。
func betterPick(challenger, current steamApp, challengerID, currentID string) bool {
	a, b := challenger.InstallDir != "", current.InstallDir != ""
	if a != b {
		return a
	}
	return challengerID < currentID
}

// normName 只留字母和数字，忽略大小写和符号：「Slay the Spire」和「SlayTheSpire」是一样的。
func normName(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// maxExes 是从安装目录里最多收多少个进程名。
const maxExes = 60

// ExesIn 收集 dir 下的 exe 文件名（全小写），最多下探三层。
// 这里不挑：哪些名字能拿来认进程由 gameproc.Running 决定，旧版本的库还要靠这份全名单
// 把混进去的进程名认出来（见 service 的 splitDiscoveredExes）。
func ExesIn(dir string) []string {
	if dir == "" {
		return nil
	}
	var names []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if depthUnder(dir, p) >= 3 || len(names) >= maxExes {
				return filepath.SkipDir
			}
			return nil
		}
		name := strings.ToLower(d.Name())
		if strings.HasSuffix(name, ".exe") && len(names) < maxExes {
			names = append(names, name)
		}
		return nil
	})
	slices.Sort(names)
	return names
}

// depthUnder 数 p 在 dir 下面第几层，dir 的直接子项是第 0 层。
func depthUnder(dir, p string) int {
	rel, err := filepath.Rel(dir, p)
	if err != nil {
		return 1 << 30
	}
	return strings.Count(rel, string(filepath.Separator))
}
