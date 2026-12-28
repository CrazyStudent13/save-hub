package gameproc

import (
	"slices"
	"strings"
)

// genericExes 是哪家软件都可能带的程序：启动器外壳、崩溃上报器、通用的运行时和工具。
// 名字对上了也说明不了是哪款游戏，所以不按名字认进程。
var genericExes = map[string]bool{
	"launcher.exe":            true,
	"game.exe":                true,
	"rpg_rt.exe":              true, // RPG Maker 2000/2003 的通用外壳
	"nw.exe":                  true, // NW.js 运行时，RPG Maker MV/MZ 等共用
	"update.exe":              true,
	"updater.exe":             true,
	"helper.exe":              true,
	"ffmpeg.exe":              true,
	"node.exe":                true,
	"python.exe":              true,
	"pythonw.exe":             true,
	"java.exe":                true,
	"javaw.exe":               true,
	"unityshadercompiler.exe": true,
	"qtwebengineprocess.exe":  true,
	"bugreporter.exe":         true,
	"oalinst.exe":             true,
}

// genericMarks 是名字里带上就算通用的片段：崩溃上报、安装器和运行库。
// 只收不会出现在游戏主程序名字里的词——Crash Bandicoot 的主程序名字里有 crash，
// 所以这里写的是 crashpad、crashreport 这些完整的词，不是 crash。
var genericMarks = []string{
	"crashpad", "crashreport", "crashhandler", "crash_handler", "bugreport",
	"redist", "dxsetup", "prereq", "setup", "install", "unins",
}

// GenericExe 判断 name 是不是哪家软件都可能带的程序（不分大小写）。
// 这两类名字光凭名字说明不了是哪款游戏，只能靠进程路径在不在安装目录里判断。
func GenericExe(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return false
	}
	if genericExes[name] {
		return true
	}
	base := strings.TrimSuffix(name, ".exe")
	return slices.ContainsFunc(genericMarks, func(mark string) bool {
		return strings.Contains(base, mark)
	})
}
