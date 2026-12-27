package scan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// RPG Maker 系列的存档文件名：MV/MZ 的 fileN.rpgsave / fileN.rmmzsave，
// 老引擎的 SaveN.rvdata2 / SaveN.rvdata / SaveN.rxdata / SaveN.lsd。
var (
	rpgModernFile = regexp.MustCompile(`(?i)^file(\d+)\.(rpgsave|rmmzsave)$`)
	rpgLegacyFile = regexp.MustCompile(`(?i)^save\d+\.(rxdata|rvdata|rvdata2|lsd)$`)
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
	type install struct {
		name, dir, appID, platform string
	}
	var installs []install
	for id, app := range apps {
		if app.InstallDir == "" || !isDir(app.InstallDir) {
			continue
		}
		installs = append(installs, install{name: app.Name, dir: app.InstallDir, appID: id, platform: PlatformSteam})
	}
	// 非 Steam 的游戏从 GuessDirs 里找。备份/下载目录里的副本不算安装，免得库里冒出很多重复游戏。
	for _, g := range guesses {
		if g.Path == "" || isBackupLike(g.Path) || !isDir(g.Path) {
			continue
		}
		installs = append(installs, install{
			name: cleanRPGName(filepath.Base(g.Path)), dir: g.Path, platform: PlatformFromInstallDir(g.Path),
		})
	}

	var out []Candidate
	for _, in := range installs {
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
			name = cleanRPGName(filepath.Base(in.dir))
		}
		out = append(out, Candidate{
			Name:        name,
			Path:        saveDir,
			Kind:        "rpgmaker",
			Trusted:     true,
			ExeNames:    exeHint(name),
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
		base := filepath.Dir(filepath.Join(pkgDir, filepath.FromSlash(info.Main)))
		if isModernRPGMakerBase(base) {
			if dir := rpgSaveDir(base); dir != "" {
				return dir
			}
		}
	}
	for _, base := range []string{
		installDir, filepath.Join(installDir, "www"),
		filepath.Join(installDir, "data"), filepath.Join(installDir, "data", "www"),
	} {
		if isModernRPGMakerBase(base) {
			if dir := rpgSaveDir(base); dir != "" {
				return dir
			}
		}
	}
	return ""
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
		if hasRPGMakerSaves(dir, rpgModernFile) {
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
		if hasRPGMakerSaves(dir, rpgLegacyFile) {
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
		if hasRPGMakerSaves(dir, rpgLegacyFile) {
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

// hasRPGMakerSaves 判断目录里有没有符合 re 的玩家存档文件（config/global 不算）。
func hasRPGMakerSaves(dir string, re *regexp.Regexp) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && re.MatchString(e.Name()) {
			return true
		}
	}
	return false
}

// cleanRPGName 去掉目录名前面的「[PC]」「[PC硬盘]」这类标记，留下游戏名。
func cleanRPGName(name string) string {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "[") {
		if i := strings.Index(name, "]"); i >= 0 && i+1 < len(name) {
			name = strings.TrimSpace(name[i+1:])
		}
	}
	if name == "" {
		return "RPG Maker 游戏"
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
