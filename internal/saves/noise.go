package saves

import (
	"path"
	"strings"
)

var noiseExt = map[string]bool{
	".log": true, ".dmp": true, ".vdf": true, ".html": true, ".htm": true,
	".upipelinecache": true, ".ushaderprecache": true, ".lock": true,
	".png": true, ".jpg": true, ".jpeg": true, ".bmp": true, ".gif": true, ".webp": true, ".ico": true,
	// 柚子社（KiriKiri）引擎的配置文件，不是存档；同样的名字在别处也当配置处理。
	".cfu": true,
	".mp4": true, ".webm": true, ".mkv": true, ".mp3": true, ".wav": true, ".ogg": true, ".flac": true,
	".exe": true, ".dll": true, ".so": true, ".pak": true, ".assetbundle": true, ".nkcache": true,
	".hash": true, ".lss": true, ".js": true, ".css": true, ".map": true,
	".txt": true, ".cfg": true, ".conf": true, ".config": true, ".prefs": true, ".json5": true,
	// 腾讯游戏 SDK 的下载任务元数据（S3_...json.TXDownloadTask），不是存档。
	".txdownloadtask": true,
}

// 存档常用扩展名。没有扩展名的文件另有判断。
var saveExt = map[string]bool{
	".sav": true, ".save": true, ".dat": true, ".data": true, ".sl2": true, ".es3": true,
	".nvlsav": true, ".ksd": true, ".blj": true, ".ds": true, ".asd": true, ".msk": true,
	".slot": true, ".profile": true, ".fs": true, ".srm": true, ".state": true,
}

// 这些扩展名是普通数据/配置用的，只有名字或所在目录像存档时才当存档。
var plainExt = map[string]bool{
	".json": true, ".ini": true, ".xml": true, ".bin": true, ".yaml": true, ".yml": true, ".toml": true,
	".csv": true, ".db": true, ".sqlite": true, ".sqlite3": true, ".props": true, ".plist": true,
	// RPG Maker 的游戏数据/脚本归档；只有 SaveN.* 才是存档。
	".rvdata2": true, ".rvdata": true, ".rxdata": true, ".lsd": true,
	".rgss3a": true, ".rgss2a": true, ".rgssad": true,
}

// 明显不是存档的目录名（小写）。按子串匹配，cache、webcache 这些都能盖到。
func noiseDir(dir string) bool {
	d := strings.ToLower(dir)
	switch {
	case d == "config" || d == "configs" || d == "logs" || d == "log" || d == "crashes" || d == "crash":
		return true
	case strings.Contains(d, "crashreport"), strings.Contains(d, "analytic"), strings.Contains(d, "cache"):
		return true
	case strings.Contains(d, "mmkv"):
		return true
	case d == "cookies":
		return true
	case d == "collectedpsos", d == "gamelet", d == "killcams", d == "sdklogs", d == "sdkdata",
		d == "persistentdownloaddir", d == "download", d == "downloads", d == "upload", d == "uploads":
		return true
	case strings.Contains(d, "download"), strings.Contains(d, "voicevedio"):
		return true
	case d == "screenshots" || d == "screenshot" || d == "backup" || d == "backups" || d == "sync":
		return true
	}
	return false
}

// 名字里带这些词的，当配置/系统文件，不算存档位。
var noiseWords = []string{
	"config", "setting", "prefs", "preference", "option", "keybind", "inputmap", "graphics",
	"display", "resolution", "locale", "language", "steam_autocloud", "savecheck", "systemsave",
	"sysconfig", "usersettings", "hosts", "cookies",
	// 柚子社（KiriKiri）引擎的全局数据/锚点文件：CG 解锁、设置和场景状态，不是玩家存档位。
	"data_anchor", "datasu", "datasc",
	// 厂商/引擎的全局元数据、缓存或照片容器，不是玩家存档位。
	"cloudsavedata", "mmkv", "persist", "prdr",
	// AliceSoft 的系统/设置文件；妮姬 SDK 的触发/持久化数据；Unity WebView 的本地库。
	"afinfo", "afbgmmode", "commonsystemdata", "msgskip", "volume", "nksd_trigger", "library",
	// Bakin 的用户配置。
	"userconf",
	// 动作游戏里的服装/外观解锁数据，不是可读档的存档位。
	"costume",
	// 引擎/游戏自带的系统数据与本地化消息文件，不是玩家存档位。
	"savemessage", "systemfile", "sysdata",
	// Easy Save 3 的存储索引（storage_index.es3）记录的是目录里文件清单，不是可读档的存档位。
	"storage_index",
	// 跨存档共享的全局数据（GlobalSave.bin 之类），不是可读档的单个存档位。
	"globalsave",
}

func noiseName(stem string) bool {
	s := strings.ToLower(stem)
	// Bakin（GxEngine）的 permanent_*.dat 是跨存档共享的全局数据，不是可读档的单个存档位。
	if strings.HasPrefix(s, "permanent_") {
		return true
	}
	for _, w := range noiseWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// inNoiseDir 判断文件是不是在配置、日志、缓存、截图这类目录下面。
func inNoiseDir(name string) bool {
	parts := strings.Split(strings.ToLower(name), "/")
	for _, d := range parts[:len(parts)-1] {
		if noiseDir(d) {
			return true
		}
	}
	return false
}

// isNoise 判断一个文件是不是明显不该当存档的（配置、日志、缓存、截图、分析数据）。
func isNoise(f File) bool {
	if inNoiseDir(f.Name) {
		return true
	}
	name := strings.ToLower(f.Name)
	parts := strings.Split(name, "/")
	base := parts[len(parts)-1]
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if noiseExt[ext] || noiseName(stem) || noiseName(base) {
		return true
	}
	// 游戏初始化时留下的 .initbak1 备份不是玩家存档位。
	if strings.Contains(base, ".initbak") {
		return true
	}
	// NVL Maker 的 global.nvlsav 是跨存档共享的全局数据，不是可读档的单个存档位。
	if ext == ".nvlsav" && stem == "global" {
		return true
	}
	if strings.Contains(stem, "cache") || strings.Contains(stem, "download") || stem == "cfg" {
		return true
	}
	// 常见的系统/引擎文件。
	switch base {
	case "player.log", "player-prev.log", "steam_autocloud.vdf", "output_log.txt", "savecheck":
		return true
	}
	// 没有扩展名的 system 是引擎的全局系统数据，不是玩家存档位。
	if stem == "system" {
		return true
	}
	return false
}

// isCandidate 判断不是噪音的文件里，哪些像存档文件。不像的（游戏资源、数据缓存）也放回其他文件。
func isCandidate(f File) bool {
	name := strings.ToLower(f.Name)
	parts := strings.Split(name, "/")
	base := parts[len(parts)-1]
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	// RPG Maker 只认 fileN / SaveN；global、config、common 等 .rpgsave/.rmmzsave 不是玩家存档位。
	if rpgModernFile.MatchString(base) || rpgLegacyFile.MatchString(base) {
		return true
	}
	if rpgModernExt[ext] || rpgLegacyExt[ext] {
		return false
	}
	if saveExt[ext] {
		return true
	}
	if strings.Contains(stem, "save") || strings.Contains(base, "存档") || strings.Contains(base, "slot") {
		return true
	}
	// 没有扩展名的（[SAVE]xxx、SGTA50015 这类）通常就是游戏的存档。
	if ext == "" {
		return true
	}
	// 在存档目录里的 json/ini/xml/bin 也认。
	for _, d := range parts[:len(parts)-1] {
		if strings.Contains(d, "save") {
			return true
		}
	}
	// 不认识的扩展名（.dontdeletethisdata 这种）多半是游戏自定义的存档格式。
	return !plainExt[ext] && !noiseExt[ext]
}
