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
	if got := tbl.Running([]string{"Hollow_Knight.EXE"}, nil, ""); !slices.Equal(got, []string{"hollow_knight.exe"}) {
		t.Errorf("Running by exe name = %v, want [hollow_knight.exe]", got)
	}
	if got := tbl.Running([]string{"celeste.exe"}, nil, ""); len(got) != 0 {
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
	if got := tbl.Running([]string{"Launcher.exe"}, nil, `d:\games\foo`); !slices.Equal(got, []string{"game.exe"}) {
		t.Errorf("Running by install dir = %v, want [game.exe]", got)
	}
	// 前缀相同的兄弟目录不算。
	if got := tbl.Running([]string{"Launcher.exe"}, nil, `D:\Games\Foo 2`); !slices.Equal(got, []string{"crashreporter.exe"}) {
		t.Errorf("Running for the sibling install dir = %v, want [crashreporter.exe]", got)
	}
	if got := tbl.Running([]string{"SECRET.EXE"}, nil, `D:\Games\Foo`); !slices.Equal(got, []string{"game.exe", "secret.exe"}) {
		t.Errorf("Running by both rules = %v, want both hits", got)
	}
}

// 预设或用户给的进程名是冲着这款游戏挑的，进程在别的目录里跑也算。
func TestRunningGivenNamesCountWhereverTheProcessLives(t *testing.T) {
	tbl := &Table{procs: []proc{
		{Name: "rdr2.exe", Path: `X:\Copies\RDR2\RDR2.exe`},
	}}
	if got := tbl.Running([]string{"RDR2.exe"}, nil, `E:\steam\steamapps\common\Red Dead Redemption 2`); !slices.Equal(got, []string{"rdr2.exe"}) {
		t.Errorf("Running = %v, want [rdr2.exe]: a given name counts even outside the install dir", got)
	}
}

// 安装目录里翻到的进程名只做补缺。曾经按名字认过，结果 QQ 和搜狗输入法的
// crashpad_handler.exe 让荒野大镖客 2 一直显示在运行——它的安装目录里碰巧也有这个名字。
func TestRunningDoesNotTrustInstallDirNamesWhenThePathIsKnown(t *testing.T) {
	const install = `E:\steam\steamapps\common\Red Dead Redemption 2`
	found := []string{"crashpad_handler.exe", "playrdr2.exe", "rdr2.exe"}
	others := &Table{procs: []proc{
		{Name: "crashpad_handler.exe", Path: `D:\Program Files\Tencent\QQNT\resources\app\win64\crashpad_handler.exe`},
		{Name: "crashpad_handler.exe", Path: `D:\SogouInput\16.11.0.6387\bugly\x64\crashpad_handler.exe`},
	}}
	if got := others.Running(nil, found, install); len(got) != 0 {
		t.Errorf("another program's crashpad_handler.exe made the game look running: %v", got)
	}

	// 进程在安装目录里：不管名字，都算。
	own := &Table{procs: []proc{{Name: "anything.exe", Path: install + `\x64\anything.exe`}}}
	if got := own.Running(nil, found, install); !slices.Equal(got, []string{"anything.exe"}) {
		t.Errorf("Running for a process inside the install dir = %v, want [anything.exe]", got)
	}

	// 拿不到进程路径时只能信名字，但通用的名字仍然不算。
	hidden := &Table{procs: []proc{
		{Name: "playrdr2.exe", Path: ""},
		{Name: "crashpad_handler.exe", Path: ""},
	}}
	if got := hidden.Running(nil, found, install); !slices.Equal(got, []string{"playrdr2.exe"}) {
		t.Errorf("Running without paths = %v, want only [playrdr2.exe]", got)
	}
}

// 前一份名单里有的按前一份算，哪怕它在后一份里是通用名字。
func TestRunningGivenNamesWinOverInstallDirNames(t *testing.T) {
	tbl := &Table{procs: []proc{{Name: "launcher.exe", Path: `X:\Elsewhere\Launcher.exe`}}}
	if got := tbl.Running([]string{"Launcher.exe"}, []string{"launcher.exe"}, `D:\Games\Foo`); !slices.Equal(got, []string{"launcher.exe"}) {
		t.Errorf("Running = %v, want [launcher.exe]: a given name is the user's call", got)
	}
}

func TestRunningIgnoresBlankNames(t *testing.T) {
	tbl := &Table{procs: []proc{{Name: "a.exe"}, {Name: "b.exe"}}}
	if got := tbl.Running([]string{"", "  ", "a.exe"}, []string{"", " "}, ""); !slices.Equal(got, []string{"a.exe"}) {
		t.Errorf("Running = %v, want [a.exe]", got)
	}
}

func TestRunningOnNilTable(t *testing.T) {
	var tbl *Table
	if got := tbl.Running([]string{"a.exe"}, nil, ""); got != nil {
		t.Errorf("nil table should report nothing, got %v", got)
	}
}
