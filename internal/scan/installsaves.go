package scan

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/CrazyStudent13/save-hub/internal/saves"
)

// installSaveCandidates 在 Steam 清单和 GuessDirs 的安装目录里找「游戏自己把存档放在
// 安装目录里」的游戏。除了已经有专门规则的 RPG Maker 和 Ren'Py，还有很多引擎（例如
// AI6WIN）把存档放在 save、save_b、savedata 这样的子目录里。这里按通用特征补上：
// 安装目录顶层有游戏 exe，并且某个像存档的子目录里确实有能认出的存档。
func installSaveCandidates(existing []Candidate, apps map[string]steamApp, guesses []DirGuess) []Candidate {
	seenInstall := map[string]bool{}
	seenSave := map[string]bool{}
	for _, c := range existing {
		if c.InstallDir != "" {
			seenInstall[NormPath(c.InstallDir)] = true
		}
		for _, p := range c.SavePaths() {
			seenSave[NormPath(p)] = true
		}
	}

	var out []Candidate
	for _, in := range steamAndGuessInstalls(apps, guesses) {
		key := NormPath(in.dir)
		if seenInstall[key] {
			continue
		}
		if isNoise(filepath.Base(in.dir)) || IsNonGameName(filepath.Base(in.dir)) {
			continue
		}
		if existingClaimsInstall(existing, in.dir) {
			continue
		}
		launchers := topLevelGameExes(in.dir)
		if len(launchers) == 0 {
			continue
		}
		saveDirs := pickInstallSaveDirs(in.dir)
		if len(saveDirs) == 0 {
			continue
		}
		saveDir := ""
		for _, d := range saveDirs {
			if !seenSave[NormPath(d)] {
				saveDir = d
				break
			}
		}
		if saveDir == "" {
			continue
		}
		var extra []string
		for _, d := range saveDirs {
			if NormPath(d) == NormPath(saveDir) {
				continue
			}
			if !seenSave[NormPath(d)] {
				extra = append(extra, d)
			}
		}
		name := in.name
		if name == "" {
			name = cleanInstallName(filepath.Base(in.dir))
		}
		if IsNonGameName(name) {
			continue
		}
		out = append(out, Candidate{
			Name:        name,
			Path:        saveDir,
			ExtraPaths:  extra,
			Kind:        KindFromInstallDir(in.dir),
			Trusted:     true,
			ExeNames:    launchers,
			InstallDir:  in.dir,
			InstallExes: ExesIn(in.dir),
			SteamAppID:  in.appID,
			Platform:    in.platform,
		})
		for _, d := range append([]string{saveDir}, extra...) {
			seenSave[NormPath(d)] = true
		}
		seenInstall[key] = true
	}
	return out
}

// existingClaimsInstall 判断已有的候选是不是已经按名字认领了这个安装目录。
// 例如 LocalLow 里扫到「Massage Shop」，安装目录叫 MassageShop：按名字猜安装目录时
// 会接上，这里就不必再按安装目录里的存档多建一条重复游戏。
func existingClaimsInstall(existing []Candidate, installDir string) bool {
	key := NormName(filepath.Base(installDir))
	if key == "" {
		return false
	}
	for _, c := range existing {
		nk := NormName(c.Name)
		if nk == "" {
			continue
		}
		if nk == key {
			return true
		}
		if length := len([]rune(nk)); length >= 4 && strings.Contains(key, nk) {
			return true
		}
		if length := len([]rune(key)); length >= 4 && strings.Contains(nk, key) {
			return true
		}
	}
	return false
}

// InstallSaveDirs 汇总嗅探器认得的、一个安装目录里可能放存档的位置，按可信度从高到低：
// SaveDirsInInstall 找的顶层存档文件夹和 Unity 数据目录里的存档，再加 RPG Maker 的存档目录
// （www\save 这类两层深的）。「添加游戏」弹窗用它给存档目录挑默认值；嗅探本身不走这里。
func InstallSaveDirs(installDir string) []string {
	out := SaveDirsInInstall(installDir)
	if hasRPGMakerMarkers(installDir) {
		if d := detectRPGMaker(installDir); d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// pickInstallSaveDir 在安装目录顶层找最像当前存档的文件夹。名字像存档、里面确实有
// 能认出的存档位才算；有好几个时选存档位修改时间最新的那个（save 和 save_b 并存时，
// 游戏最近写入的那一份才是现在用的）。
func pickInstallSaveDir(installDir string) string {
	dirs := pickInstallSaveDirs(installDir)
	if len(dirs) == 0 {
		return ""
	}
	return dirs[0]
}

// pickInstallSaveDirs 和 pickInstallSaveDir 一样，但返回安装目录下所有真放了存档的
// 文件夹，按修改时间从新到旧排；时间相同优先名字就在存档名单里的，再按路径排。
func pickInstallSaveDirs(installDir string) []string {
	dirs, _, ok := sub(installDir)
	if !ok {
		return nil
	}
	sort.Strings(dirs)
	type found struct {
		path   string
		latest time.Time
		exact  bool
	}
	var all []found
	for _, d := range dirs {
		low := strings.ToLower(d)
		if !isSaveDirName(low) {
			continue
		}
		full := filepath.Join(installDir, d)
		if isEmpty(full) {
			continue
		}
		layout := saves.Analyze(collectSaveFiles(full, 3, 5000))
		if len(layout.Slots) == 0 {
			continue
		}
		var latest time.Time
		for _, s := range layout.Slots {
			if s.Time.After(latest) {
				latest = s.Time
			}
		}
		all = append(all, found{path: full, latest: latest, exact: saveDirNames[low]})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if !all[i].latest.Equal(all[j].latest) {
			return all[i].latest.After(all[j].latest)
		}
		if all[i].exact != all[j].exact {
			return all[i].exact
		}
		return all[i].path < all[j].path
	})
	out := make([]string, 0, len(all))
	for _, f := range all {
		out = append(out, f.path)
	}
	return out
}

// topLevelGameExes 返回安装目录顶层的游戏 exe（小写带 .exe），跳过安装器、卸载器、
// 崩溃上报器和运行库安装程序。
func topLevelGameExes(dir string) []string {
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

// topLevelExeStems 收这一层的 exe 名（去掉扩展名、小写）。不在这里挑主程序：
// 哪些名字能拿来和游戏名比对由调用方决定。
func topLevelExeStems(entries []os.DirEntry) []string {
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			continue
		}
		stem := strings.ToLower(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
		if stem != "" {
			out = append(out, stem)
		}
	}
	sort.Strings(out)
	return out
}
