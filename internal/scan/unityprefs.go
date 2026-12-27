package scan

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// attachUnityPrefsInstallDirs 给走注册表存档的 Unity 候选找安装目录。
// 按安装目录里的 <exe>_Data\app.info 对公司和产品名，不按文件夹名对，
// 所以「监视器扮演」这种目录名和产品名完全不同的游戏也能接上。
// 位于「备份」这类目录里的副本也认，因为注册表存档只有一份，认到的是能跑的那份就行。
func attachUnityPrefsInstallDirs(cands []Candidate, guesses []DirGuess) {
	type install struct {
		dir        string
		backupLike bool
		exeTime    time.Time // 顶层游戏 exe 的最近修改时间，用来在多个副本里挑更新的那份
	}
	matches := map[string][]install{}
	for _, g := range guesses {
		if g.Path == "" || len(g.Exes) == 0 || !isDir(g.Path) {
			continue
		}
		dirs, _, ok := sub(g.Path)
		if !ok {
			continue
		}
		for _, d := range dirs {
			low := strings.ToLower(d)
			if !strings.HasSuffix(low, "_data") {
				continue
			}
			// 只认和顶层 exe 同名的数据目录，避免把装着多个游戏的外层目录当成安装位置。
			if !slices.Contains(g.Exes, strings.TrimSuffix(low, "_data")) {
				continue
			}
			company, product, ok := readUnityAppInfo(filepath.Join(g.Path, d, "app.info"))
			if !ok {
				continue
			}
			key := strings.ToLower(company) + "\x00" + strings.ToLower(product)
			matches[key] = append(matches[key], install{
				dir:        g.Path,
				backupLike: isBackupLike(g.Path),
				exeTime:    newestGameExeModTime(g.Path),
			})
		}
	}
	if len(matches) == 0 {
		return
	}
	for i := range cands {
		c := &cands[i]
		if c.RegistryKey == "" || c.InstallDir != "" || c.Path == "" {
			continue
		}
		vendor := filepath.Base(filepath.Dir(c.Path))
		product := filepath.Base(c.Path)
		list := matches[strings.ToLower(vendor)+"\x00"+strings.ToLower(product)]
		if len(list) == 0 {
			continue
		}
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].backupLike != list[j].backupLike {
				return !list[i].backupLike
			}
			if !list[i].exeTime.Equal(list[j].exeTime) {
				return list[i].exeTime.After(list[j].exeTime)
			}
			return list[i].dir < list[j].dir
		})
		dir := list[0].dir
		c.InstallDir = dir
		c.InstallExes = ExesIn(dir)
		if exes := topLevelGameExes(dir); len(exes) > 0 {
			c.ExeNames = exes
		}
		c.Trusted = true
	}
}

// newestGameExeModTime 返回安装目录顶层游戏 exe 里最新的修改时间；读不到返回零值。
func newestGameExeModTime(dir string) time.Time {
	var newest time.Time
	for _, name := range topLevelGameExes(dir) {
		info, err := os.Stat(filepath.Join(dir, name))
		if err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	return newest
}

// readUnityAppInfo 读 Unity 的 <游戏>_Data\app.info：前两行是公司名和产品名。
func readUnityAppInfo(path string) (company, product string, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", false
	}
	text := strings.TrimPrefix(string(data), "\uFEFF")
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line != "" {
			lines = append(lines, line)
		}
		if len(lines) == 2 {
			break
		}
	}
	if len(lines) < 2 || lines[0] == "" || lines[1] == "" {
		return "", "", false
	}
	return lines[0], lines[1], true
}
