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

// genericExe 判断 name（全小写、带 .exe）是不是哪家软件都可能带的程序。
func genericExe(name string) bool {
	if genericExes[name] {
		return true
	}
	base := strings.TrimSuffix(name, ".exe")
	return slices.ContainsFunc(genericMarks, func(mark string) bool {
		return strings.Contains(base, mark)
	})
}
