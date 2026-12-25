package gameproc

import (
	"slices"
	"testing"
)

func TestRunningMatchesByExeName(t *testing.T) {
	tbl := &Table{procs: []proc{
		{Name: "explorer.exe", Path: `C:\Windows\explorer.exe`},
		{Name: "hollow_knight.exe", Path: `D:\Games\Hollow Knight\hollow_knight.exe`},
	}}
	if got := tbl.Running([]string{"Hollow_Knight.EXE"}, ""); !slices.Equal(got, []string{"hollow_knight.exe"}) {
		t.Errorf("Running by exe name = %v, want [hollow_knight.exe]", got)
	}
	if got := tbl.Running([]string{"celeste.exe"}, ""); len(got) != 0 {
		t.Errorf("Running for a game that is not running = %v", got)
	}
}

func TestRunningMatchesByInstallDir(t *testing.T) {
	tbl := &Table{procs: []proc{
		{Name: "game.exe", Path: `D:\Games\Foo\Binaries\Win64\game.exe`},
		{Name: "crashreporter.exe", Path: `D:\Games\Foo 2\CrashReporter.exe`},
		{Name: "notepad.exe", Path: `C:\Windows\notepad.exe`},
		{Name: "secret.exe", Path: ""}, // 路径拿不到的进程只能靠名字
	}}
	// 安装目录下面的进程都算，哪怕名字对不上。
	if got := tbl.Running([]string{"Launcher.exe"}, `d:\games\foo`); !slices.Equal(got, []string{"game.exe"}) {
		t.Errorf("Running by install dir = %v, want [game.exe]", got)
	}
	// 前缀相同的兄弟目录不算。
	if got := tbl.Running([]string{"Launcher.exe"}, `D:\Games\Foo 2`); !slices.Equal(got, []string{"crashreporter.exe"}) {
		t.Errorf("Running for the sibling install dir = %v, want [crashreporter.exe]", got)
	}
	if got := tbl.Running([]string{"SECRET.EXE"}, `D:\Games\Foo`); !slices.Equal(got, []string{"game.exe", "secret.exe"}) {
		t.Errorf("Running by both rules = %v, want both hits", got)
	}
}

func TestRunningIgnoresBlankNames(t *testing.T) {
	tbl := &Table{procs: []proc{{Name: "a.exe"}, {Name: "b.exe"}}}
	if got := tbl.Running([]string{"", "  ", "a.exe"}, ""); !slices.Equal(got, []string{"a.exe"}) {
		t.Errorf("Running = %v, want [a.exe]", got)
	}
}

func TestRunningOnNilTable(t *testing.T) {
	var tbl *Table
	if got := tbl.Running([]string{"a.exe"}, ""); got != nil {
		t.Errorf("nil table should report nothing, got %v", got)
	}
}
