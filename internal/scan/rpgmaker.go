package scan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/saves"
)

// rpgMakerCandidates 在 Steam 清单的安装目录和 GuessDirs 的目录里找 RPG Maker 游戏。
// 找不到存档目录、或者存档目录里只有 config/global 这类全局文件的，不产生候选。
func rpgMakerCandidates(existing []Candidate, apps map[string]steamApp, guesses []DirGuess) []Candidate {
	seenSave := map[string]bool{}
	seenInstall := map[string]bool{}
	for _, c := range existing {
		if c.Path != "" {
			seenSave[NormPath(c.Path)] = true
		}
		if c.InstallDir != "" {
			seenInstall[NormPath(c.InstallDir)] = true
		}
	}
	var out []Candidate
	for _, in := range steamAndGuessInstalls(apps, guesses) {
		installKey := NormPath(in.dir)
		if seenInstall[installKey] {
			continue
		}
		// 先做便宜的标记检查，绝大多数目录不用读文件。
		if !hasRPGMakerMarkers(in.dir) {
			continue
		}
		saveDir := detectRPGMaker(in.dir)
		if saveDir == "" {
			continue
		}
		saveKey := NormPath(saveDir)
		if seenSave[saveKey] {
			continue
		}
		installExes := ExesIn(in.dir)
		if installExes == nil {
			installExes = []string{}
		}
		name := in.name
		if name == "" {
			name = cleanInstallName(filepath.Base(in.dir))
		}
		out = append(out, Candidate{
			Name:        name,
			Path:        saveDir,
			Kind:        KindRPGMaker,
			Trusted:     true,
			ExeNames:    topLevelGameExes(in.dir),
			InstallDir:  in.dir,
			InstallExes: installExes,
			SteamAppID:  in.appID,
			Platform:    in.platform,
		})
		seenSave[saveKey] = true
		seenInstall[installKey] = true
	}
	return out
}

// hasRPGMakerMarkers 只看几个固定位置，判断这个目录值不值得进一步识别。
func hasRPGMakerMarkers(dir string) bool {
	for _, rel := range []string{
		"package.json", "data/package.json", "www/package.json",
		"www/js/rpg_core.js", "www/js/rmmz_core.js",
		"js/rpg_core.js", "js/rmmz_core.js",
		"data/js/rpg_core.js", "data/js/rmmz_core.js",
		"data/www/js/rpg_core.js", "data/www/js/rmmz_core.js",
		"Game.ini", "RPG_RT.ini", "RPG_RT.exe",
	} {
		if fileExists(filepath.Join(dir, filepath.FromSlash(rel))) {
			return true
		}
	}
	return false
}

// detectRPGMaker 返回存档目录；认不出或没有真实存档就返回空。
func detectRPGMaker(installDir string) string {
	if dir := detectModernRPGMaker(installDir); dir != "" {
		return dir
	}
	if dir := detectRGSS(installDir); dir != "" {
		return dir
	}
	return detectRPG2000(installDir)
}

// detectModernRPGMaker 处理 MV / MZ。存档目录是 package.json 里 main 所在目录下的 save：
// main=www/index.html → www\save；main=index.html → save；data\www\index.html → data\www\save。
func detectModernRPGMaker(installDir string) string {
	for _, base := range modernRPGMakerBases(installDir) {
		if dir := rpgSaveDir(base); dir != "" {
			return dir
		}
	}
	return ""
}

// modernRPGMakerBases 按优先级列出有 MV / MZ 核心脚本的目录。
func modernRPGMakerBases(installDir string) []string {
	var bases []string
	seen := map[string]bool{}
	add := func(base string) {
		if !isModernRPGMakerBase(base) {
			return
		}
		key := NormPath(base)
		if seen[key] {
			return
		}
		seen[key] = true
		bases = append(bases, base)
	}
	for _, pkgDir := range []string{installDir, filepath.Join(installDir, "data"), filepath.Join(installDir, "www")} {
		pkg := filepath.Join(pkgDir, "package.json")
		data, err := os.ReadFile(pkg)
		if err != nil {
			continue
		}
		var info struct {
			Main string `json:"main"`
		}
		if json.Unmarshal(data, &info) != nil || info.Main == "" {
			continue
		}
		add(filepath.Dir(filepath.Join(pkgDir, filepath.FromSlash(info.Main))))
	}
	for _, base := range []string{
		installDir, filepath.Join(installDir, "www"),
		filepath.Join(installDir, "data"), filepath.Join(installDir, "data", "www"),
	} {
		add(base)
	}
	return bases
}

// isModernRPGMakerBase 看 core 脚本：MV 是 js/rpg_core.js，MZ 是 js/rmmz_core.js。
func isModernRPGMakerBase(base string) bool {
	for _, js := range []string{"rpg_core.js", "rmmz_core.js"} {
		if fileExists(filepath.Join(base, "js", js)) {
			return true
		}
	}
	return false
}

// rpgSaveDir 返回 base 下的 save 目录；存在 fileN.rpgsave/fileN.rmmzsave 才算。
// Windows 不区分大小写，Save/ 和 save/ 都能找到；其它系统按实际文件名试一下 Save 变体。
func rpgSaveDir(base string) string {
	for _, name := range []string{"save", "Save", "SAVE"} {
		dir := filepath.Join(base, name)
		if hasRPGMakerSaves(dir, saves.IsRPGMakerModernSave) {
			return dir
		}
	}
	return ""
}

// detectRGSS 处理 XP / VX / VX Ace：Game.ini 里出现 RGSS，并且有真实 SaveN.rvdata2 等。
func detectRGSS(installDir string) string {
	ini, err := os.ReadFile(filepath.Join(installDir, "Game.ini"))
	if err != nil || !strings.Contains(strings.ToUpper(string(ini)), "RGSS") {
		return ""
	}
	for _, dir := range rpgSaveCandidates(installDir) {
		if hasRPGMakerSaves(dir, saves.IsRPGMakerLegacySave) {
			return dir
		}
	}
	return ""
}

// detectRPG2000 处理 2000/2003：有 RPG_RT.ini / RPG_RT.exe，并且有真实 SaveN.lsd。
func detectRPG2000(installDir string) string {
	if !fileExists(filepath.Join(installDir, "RPG_RT.exe")) && !fileExists(filepath.Join(installDir, "RPG_RT.ini")) {
		return ""
	}
	for _, dir := range rpgSaveCandidates(installDir) {
		if hasRPGMakerSaves(dir, saves.IsRPGMakerLegacySave) {
			return dir
		}
	}
	return ""
}

// rpgSaveCandidates 是老引擎可能放存档的位置：游戏根目录，或名字像存档文件夹的一层子目录。
func rpgSaveCandidates(installDir string) []string {
	out := []string{installDir}
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		low := strings.ToLower(e.Name())
		if strings.Contains(low, "save") || strings.Contains(low, "存档") {
			out = append(out, filepath.Join(installDir, e.Name()))
		}
	}
	return out
}

// hasRPGMakerSaves 判断目录里有没有玩家存档文件（config/global 不算）。
func hasRPGMakerSaves(dir string, isSave func(string) bool) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && isSave(e.Name()) {
			return true
		}
	}
	return false
}
