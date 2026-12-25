// Package gameproc 判断某款游戏是不是正在运行。
//
// 依据有两条：进程名对得上游戏的可执行文件；进程的可执行文件在游戏安装目录里。
// 两条都是尽力而为——游戏进程名对不上、又不知道安装目录时就查不出来。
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

// Running 返回和这款游戏对得上的进程名，没有就是空。
// exeNames 是游戏可能的进程名，不分大小写；installDir 非空时，
// 可执行文件在它下面的进程也算。
func (t *Table) Running(exeNames []string, installDir string) []string {
	if t == nil {
		return nil
	}
	names := make(map[string]bool, len(exeNames))
	for _, n := range exeNames {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			names[n] = true
		}
	}
	prefix := ""
	if installDir != "" {
		prefix = strings.ToLower(filepath.Clean(installDir)) + string(filepath.Separator)
	}
	var hits []string
	for _, p := range t.procs {
		if names[p.Name] || (prefix != "" && strings.HasPrefix(strings.ToLower(p.Path), prefix)) {
			hits = append(hits, p.Name)
		}
	}
	slices.Sort(hits)
	return slices.Compact(hits)
}
