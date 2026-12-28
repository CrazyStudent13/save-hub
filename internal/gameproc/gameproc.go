// Package gameproc 判断某款游戏是不是正在运行。
//
// 依据有三条：
//
//   - 进程的可执行文件在游戏的安装目录里。拿得到路径时这条最可靠。
//   - 进程名对得上预设或用户给的进程名。这些名字是冲着这款游戏挑的，进程在别的目录里跑也算。
//   - 拿不到进程路径时，进程名对得上安装目录里翻到的、不是通用程序的名字。
//
// 通用的进程名（game.exe、launcher.exe 这类）不管写在哪份名单里都不按名字认，
// 只靠进程在不在安装目录里判断：很多游戏的主程序都叫 Game.exe。
// 三条都是尽力而为——安装目录不知道、进程名也对不上时就查不出来。
// 所以它只是第一道拦阻，写存档前的最后一道保险是恢复失败时回滚。
package gameproc

import (
	"path/filepath"
	"slices"
	"strings"
)

// proc 是一个正在运行的进程。Name 全小写；Path 在拿不到时为空（比如别人的提权进程）。
type proc struct {
	Name string
	Path string
}

// Table 是某一时刻的进程快照，可以拿来依次核对多款游戏。
type Table struct {
	procs []proc
}

// Proc 是 NewTable 里的一个进程。
type Proc struct {
	Name string
	Path string
}

// NewTable 用一份已知的进程建快照。Load 的快照来自系统，这里给测试里搭场景用。
func NewTable(procs []Proc) *Table {
	t := &Table{}
	for _, p := range procs {
		t.procs = append(t.procs, proc{Name: strings.ToLower(p.Name), Path: p.Path})
	}
	return t
}

// Running 返回和这款游戏对得上的进程名，没有就是空。
//
// exeNames 是预设或用户给的进程名，不分大小写，名字对上就算。
// 扫描规则也可能把安装目录顶层的 exe 收进来，所以通用名字在这里同样不按名字认。
// installExes 是在 installDir 里翻到的全部 exe 名，只拿来补缺：里面常混着崩溃上报器、
// 安装包这类别家软件也有的程序，按名字认会被冒充——QQ 的 crashpad_handler.exe 能让
// 带着同名文件的荒野大镖客 2 显示在运行。所以它们只在拿不到进程路径时才按名字算，
// 通用的名字永远不算；拿得到路径就看路径在不在 installDir 里。
func (t *Table) Running(exeNames, installExes []string, installDir string) []string {
	if t == nil {
		return nil
	}
	strong := nameSet(exeNames)
	for name := range strong {
		if GenericExe(name) {
			delete(strong, name)
		}
	}
	weak := nameSet(installExes)
	for name := range weak {
		if GenericExe(name) {
			delete(weak, name)
		}
	}
	prefix := ""
	if installDir != "" {
		prefix = strings.ToLower(filepath.Clean(installDir)) + string(filepath.Separator)
	}
	var hits []string
	for _, p := range t.procs {
		path := strings.ToLower(p.Path)
		switch {
		case strong[p.Name],
			prefix != "" && strings.HasPrefix(path, prefix),
			p.Path == "" && weak[p.Name]:
			hits = append(hits, p.Name)
		}
	}
	slices.Sort(hits)
	return slices.Compact(hits)
}

// nameSet 把一份进程名变成查找表：去空白、全小写，空名不要。
func nameSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			set[n] = true
		}
	}
	return set
}
