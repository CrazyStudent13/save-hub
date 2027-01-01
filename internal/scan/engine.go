package scan

import (
	"path/filepath"
	"strings"
)

// KindRPGMaker、KindAI6Win 和 KindNScripter 是引擎标识，scan 和 service 共用。
const (
	KindRPGMaker  = "rpgmaker"
	KindAI6Win    = "ai6win"
	KindNScripter = "nscripter"
)

// KindFromInstallDir 从安装目录里的文件再看一眼引擎，作为存档目录特征的补充。
// 只认有代表性的文件或目录，认不出来返回空串，不硬猜。
func KindFromInstallDir(dir string) string {
	if !isDir(dir) {
		return ""
	}
	dirs, files, ok := sub(dir)
	if !ok {
		return ""
	}
	hasDir := map[string]bool{}
	for _, d := range dirs {
		hasDir[strings.ToLower(d)] = true
	}
	hasFile := map[string]bool{}
	for _, f := range files {
		hasFile[strings.ToLower(f)] = true
	}

	// Unity：UnityPlayer.dll、崩溃上报器，或 <游戏>_Data 下的特征文件。
	if hasFile["unityplayer.dll"] || hasFile["unitycrashhandler64.exe"] || hasFile["unitycrashhandler32.exe"] {
		return "unity"
	}
	for _, d := range dirs {
		if !strings.HasSuffix(strings.ToLower(d), "_data") {
			continue
		}
		data := filepath.Join(dir, d)
		if fileExists(filepath.Join(data, "globalgamemanagers")) || isDir(filepath.Join(data, "Managed")) {
			return "unity"
		}
	}

	// Unreal：工程文件、打包清单，或 Engine/Binaries。
	for _, f := range files {
		low := strings.ToLower(f)
		if strings.HasSuffix(low, ".uproject") {
			return "unreal"
		}
		if strings.HasPrefix(low, "manifest_") && strings.HasSuffix(low, "files_win64.txt") {
			return "unreal"
		}
	}
	if hasDir["engine"] && isDir(filepath.Join(dir, "Engine", "Binaries")) {
		return "unreal"
	}

	// Rockstar RAGE：顶层有 .rpf 资源包，或者 GTA / 荒野大镖客的主程序。
	if hasFile["gta5.exe"] || hasFile["gta5_enhanced.exe"] || hasFile["playgta5.exe"] ||
		hasFile["rdr2.exe"] || hasFile["playrdr2.exe"] ||
		hasFile["gtaiv.exe"] || hasFile["maxpayne3.exe"] {
		return "rage"
	}
	for _, f := range files {
		if strings.HasSuffix(strings.ToLower(f), ".rpf") {
			return "rage"
		}
	}

	// AI6WIN：有 emotedriver.dll，或有 AI6WIN 的 FileInfo.xml 和 .arc 资源包。
	if isAI6WinInstall(dir) {
		return KindAI6Win
	}

	// NScripter / ONScripter：顶层有能读出定义区的脚本。
	if isNScripterInstall(dir) {
		return KindNScripter
	}

	// RPG Maker：看 package.json / core 脚本、Game.ini 的 RGSS 或 RPG_RT 标记，
	// 并且要有真实玩家存档，避免把只有 package.json 的其他游戏认进来。
	if detectRPGMaker(dir) != "" {
		return KindRPGMaker
	}
	return ""
}
