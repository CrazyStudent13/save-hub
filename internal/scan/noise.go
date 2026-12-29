package scan

import "strings"

// noise 是常见的非游戏软件和系统目录（一律小写）。碰到这些名字的文件夹直接跳过。
// 「漫游」「本地」这些位置靠存档特征已经能滤掉绝大多数，这份名单只是补充；
// LocalLow 下的厂商目录没有特征可看，主要靠它。
var noise = map[string]bool{
	// 系统和硬件
	"temp": true, "ebwebview": true, "package cache": true, "packages": true,
	"programs": true, "crashdumps": true, "d3dscache": true, "connecteddevicesplatform": true,
	"microsoft": true, "windows master": true, "amd": true, "intel": true, "nvidia": true,
	"realtek": true, "sun": true, "oracle": true, "apple": true,

	// 开发工具和办公软件
	"adobe": true, "unity": true, "unityhub": true, "godot": true, "unrealengine": true,
	"tokens":            true, // Ren'Py 自己的 itch.io 令牌文件，也放在 RenPy 目录下
	"epicgameslauncher": true, "jetbrains": true, "code": true, "cursor": true,
	"postman": true, "apipost": true, "docker": true, "docker desktop": true, "figma": true,
	"github": true, "github desktop": true, "visual studio": true,
	"visual studio setup": true, "navicat": true, "sketchup": true,
	"trimble connect for sketchup": true, "stardock": true, "typora": true,
	"subversion": true, "tortoisegit": true, "tortoisesvn": true, "electron": true,
	"chromium": true, "mozilla": true,

	// 国内常用软件
	"tencent": true, "tencent files": true, "qq": true, "qqex": true,
	"wechat files": true, "wxwork": true, "wemeetapp": true, "qqpcmgr": true,
	"thunder network": true, "xlgame": true, "kook": true, "netease": true,
	"cloudmusic": true, "baidu": true, "baidunetdisk": true, "baiduyunguanjia": true,
	"baiduyunkernel": true, "alibaba": true, "dingtalk": true, "quark-cloud-drive": true,
	"yodao": true, "youdao": true, "ynote-desktop": true, "yuque-desktop": true,
	"hbuilder x": true, "hbuilderprojects": true, "sunlogin files": true, "oray": true,
	"todesk": true, "rustdesk": true, "mobaxterm": true, "motrix": true, "picgo": true,
	"synologydrive": true, "bitvise": true, "kingsoft": true, "kingsoftdata": true,
	"wps": true, "wps cloud files": true, "wpsdrive": true, "sogoupy": true,
	"sogoupy.users": true, "den4b": true,

	// 平台和启动器
	"valve": true, "steam": true, "steam++": true, "watt toolkit": true, "epic games": true,
	"uplay": true, "ubisoft": true, "ubisoft game launcher": true, "ubisoft connect": true,
	"origin": true, "xbox": true, "leap motion": true,
	"oculus": true, "magicleap": true, "openvr": true, "htc": true, "razer": true,
	"logitech": true, "mumuplayer": true, "mumnxdevice": true, "leidian9": true,
	"bluestacks": true, "noxsrv": true, "hd-player": true,
	"hd-multiinstancemanager": true,

	// 带反作弊的网游：存档在服务器上，本地目录没有备份的意义
	"dnf": true, "hotta": true, "valorant": true, "league of legends": true,

	// 其他容易撞上的
	"daum": true, "discord": true, "spotify": true, "zoom": true, "teams": true,
	"slack": true, "notion": true, "obsidian": true, "downloader": true, "updater": true,
	"gameanalytics": true, "cef": true, "scanned documents": true, "fax": true,
}

func isNoise(name string) bool {
	return noise[strings.ToLower(name)]
}

// nonGameNames 是能明确确认不是游戏的工具/组件（规范化后的名字）。
// 这些目录即使带着 Unity / Unreal 的日志或 Saved 结构，也不该当成可管理存档的游戏。
var nonGameNames = map[string]bool{
	"live2dviewerex":             true,
	"live2dviewerexcontrolpanel": true,
}

// IsNonGameName 判断一个候选名字是不是明确的非游戏：
// 已知工具名单，以及引擎的崩溃上报器（CrashReportClient 一类）。
func IsNonGameName(name string) bool {
	key := normName(name)
	if key == "" {
		return false
	}
	if nonGameNames[key] {
		return true
	}
	return strings.HasPrefix(key, "crashreport")
}

// saveExts 是一看到就能认定是存档的扩展名。.dat、.json 这些太常见的不算。
// RPG Maker 的存档还要对上 fileN / SaveN 的名字，交给 saves.IsRPGMakerSave 判断。
var saveExts = map[string]bool{
	".sav": true, ".save": true, // 通用
	".es3": true, // Easy Save（Unity 插件）
	".ksd": true, // 吉里吉里
}

// saveDirNames 是专门用来放存档的目录名（一律小写）。
var saveDirNames = map[string]bool{
	"saves": true, "quicksaves": true, "autosaves": true,
	"savegames": true, "savedata": true, "saved games": true,
	"save data": true, "save": true, "存档": true,
}

// isBundledSaveName 判断目录名是不是随游戏附带的「全 CG 存档」「全回想存档」这类
// 别人打好的存档副本，不是游戏正在用的存档目录。
func isBundledSaveName(name string) bool {
	low := strings.ToLower(name)
	for _, mark := range []string{"全cg", "cg存档", "all_cg", "全回想", "回想存档", "全解锁", "解锁存档"} {
		if strings.Contains(low, mark) {
			return true
		}
	}
	return false
}

// isSaveDirName 判断目录名像不像专门放存档的：除了固定名单，也认 save_base、
// save-data、savefiles 这类常见变体。像不算数，调用方还要确认里面真有存档。
func isSaveDirName(name string) bool {
	low := strings.ToLower(name)
	if isBundledSaveName(low) {
		return false
	}
	if saveDirNames[low] {
		return true
	}
	for _, prefix := range []string{"save_", "save-", "save ", "savedata", "savegame", "savefile"} {
		if strings.HasPrefix(low, prefix) {
			return true
		}
	}
	return strings.Contains(low, "存档")
}

// engineRoots 是「漫游」目录下由各引擎规则专门处理的目录，通用规则不再进去。
var engineRoots = map[string]bool{
	"renpy": true, "godot": true,
	"goldberg steamemu saves": true, // Goldberg 模拟器，旧名
	"gse saves":               true, // Goldberg 模拟器，改名后的新名
}

func isEngineRoot(name string) bool {
	return engineRoots[strings.ToLower(name)]
}

// isSteamEmuRoot 判断是不是 Steam 模拟器放存档的根目录。
func isSteamEmuRoot(name string) bool {
	name = strings.ToLower(name)
	return name == "goldberg steamemu saves" || name == "gse saves"
}
