package service

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/gameproc"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// procsWithPaths 是带路径的进程表桩，认进程的规则走真的 gameproc。
type procsWithPaths []gameproc.Proc

func (p procsWithPaths) Running(exeNames, installExes []string, installDir string) []string {
	return gameproc.NewTable(p).Running(exeNames, installExes, installDir)
}

// 旧版本的库把安装目录里翻到的进程名都记在 ExeNames 里，检测时一律按名字认。
// QQ 和搜狗输入法的 crashpad_handler.exe 因此让荒野大镖客 2 一直显示在运行——
// 它的安装目录里碰巧也有这个名字。刷新一次之后，旧条目要被挪到现在的存法上。
func TestRefreshStopsAnotherProgramsCrashpadFromPassingAsTheGame(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "games", "Red Dead Redemption 2")
	for _, rel := range []string{"RDR2.exe", "PlayRDR2.exe", `x64\crashpad\release\crashpad_handler.exe`} {
		f.write(filepath.Join(install, rel), "exe")
	}
	g := f.addLaunchGame("Red Dead Redemption 2", f.newSaveDir("Red Dead Redemption 2 的存档", "save"), install, "1174180")
	// 退回旧版本的存法：三个名字都在 ExeNames 里，没有 InstallExes。
	if err := f.svc.store.Update(func(l *store.Library) error {
		i := slices.IndexFunc(l.Games, func(x store.Game) bool { return x.ID == g.ID })
		if i < 0 {
			t.Fatalf("game %s is not in the library", g.ID)
		}
		l.Games[i].ExeNames = []string{"crashpad_handler.exe", "playrdr2.exe", "rdr2.exe"}
		l.Games[i].InstallExes = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	qq := procsWithPaths{{Name: "crashpad_handler.exe", Path: `D:\Program Files\Tencent\QQNT\resources\app\win64\crashpad_handler.exe`}}
	f.svc.loadProcs = func() (procTable, error) { return qq, nil }

	// 还没刷新时是旧的存法：crashpad_handler.exe 还在 ExeNames 里，但通用名字不按名字认，
	// 所以 QQ 的崩溃上报进程不会被当成这款游戏。
	if got := f.get(g.ID).Running; len(got) != 0 {
		t.Fatalf("before the refresh Running = %v, a generic name must not pass as the game", got)
	}

	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	stored, _ := f.svc.store.Library().Find(g.ID)
	if slices.Contains(stored.ExeNames, "crashpad_handler.exe") {
		t.Errorf("ExeNames = %v, the names found in the install dir should have moved out", stored.ExeNames)
	}
	if !slices.Contains(stored.InstallExes, "crashpad_handler.exe") {
		t.Errorf("InstallExes = %v, want it to hold what the install dir contains", stored.InstallExes)
	}
	if got := f.get(g.ID).Running; len(got) != 0 {
		t.Errorf("after the refresh Running = %v, QQ's crashpad_handler.exe must not pass as the game", got)
	}

	// 游戏自己跑起来才算：可执行文件在安装目录里。
	f.svc.loadProcs = func() (procTable, error) {
		return procsWithPaths{{Name: "RDR2.exe", Path: filepath.Join(install, "RDR2.exe")}}, nil
	}
	if got := f.get(g.ID).Running; !slices.Equal(got, []string{"rdr2.exe"}) {
		t.Errorf("Running = %v, want [rdr2.exe] when the game itself is running", got)
	}
}

// 两款游戏的主程序都叫 Game.exe：一款跑起来时，另一款不能被标成正在运行。
// 打工新妻莉安娜的旧条目 ExeNames 里带着扫描写进来的通用名 game.exe。
func TestRunningDoesNotLetGameExePassAsAnotherGame(t *testing.T) {
	f := newFixture(t)
	leannaDir := filepath.Join(f.home, "games", "Leanna's Slice of Life")
	maidDir := filepath.Join(f.home, "games", "Miss Lisette's Assassin Maid")
	leanna := f.addLaunchGame("Leanna's Slice of Life", "", leannaDir, "1013870")
	maid := f.addLaunchGame("Miss Lisette's Assassin Maid", "", maidDir, "1071490")
	if err := f.svc.store.Update(func(l *store.Library) error {
		for i := range l.Games {
			if l.Games[i].ID == leanna.ID || l.Games[i].ID == maid.ID {
				l.Games[i].ExeNames = []string{"game.exe"}
				l.Games[i].InstallExes = []string{"game.exe"}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.svc.loadProcs = func() (procTable, error) {
		return procsWithPaths{{Name: "Game.exe", Path: filepath.Join(maidDir, "Game.exe")}}, nil
	}

	got, err := f.svc.RunningGames()
	if err != nil {
		t.Fatal(err)
	}
	if hits, ok := got[leanna.ID]; ok {
		t.Errorf("Leanna's Slice of Life shows running (%v) while only Miss Lisette's Assassin Maid is", hits)
	}
	if hits, ok := got[maid.ID]; !ok || !slices.Equal(hits, []string{"game.exe"}) {
		t.Errorf("Miss Lisette's Assassin Maid running = %v, want [game.exe]", hits)
	}
}

func TestSplitDiscoveredExes(t *testing.T) {
	install := t.TempDir()
	for _, rel := range []string{"Game.exe", `Binaries\CrashReportClient.exe`} {
		p := filepath.Join(install, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 旧条目：没有 InstallExes。安装目录里找得到的名字是当年从里面收的，挪出去；
	// 找不到的 mytool.exe 是用户填的，留着。
	g := store.Game{InstallDir: install, ExeNames: []string{"crashreportclient.exe", "game.exe", "mytool.exe"}}
	splitDiscoveredExes(&g)
	if !slices.Equal(g.ExeNames, []string{"mytool.exe"}) {
		t.Errorf("ExeNames = %v, want only the name the install dir doesn't have", g.ExeNames)
	}
	if !slices.Equal(g.InstallExes, []string{"crashreportclient.exe", "game.exe"}) {
		t.Errorf("InstallExes = %v, want what the install dir contains", g.InstallExes)
	}

	// 再拆一次不动：挪出去又由预设补回 ExeNames 的名字要留得住。
	g.ExeNames = []string{"game.exe", "mytool.exe"}
	splitDiscoveredExes(&g)
	if !slices.Equal(g.ExeNames, []string{"game.exe", "mytool.exe"}) {
		t.Errorf("a second split changed ExeNames to %v", g.ExeNames)
	}

	// 不知道安装目录的旧条目只做标记，名单不动。
	g = store.Game{ExeNames: []string{"knight.exe"}}
	splitDiscoveredExes(&g)
	if g.InstallExes == nil || len(g.InstallExes) != 0 || !slices.Equal(g.ExeNames, []string{"knight.exe"}) {
		t.Errorf("without an install dir: exeNames=%v installExes=%v, want the names kept and an empty array", g.ExeNames, g.InstallExes)
	}
}

func TestMergeIntoTakesInstallExesFromCandidate(t *testing.T) {
	g := store.Game{ExeNames: []string{"knight.exe"}, InstallExes: []string{}}
	mergeInto(&g, scan.Candidate{
		ExeNames:    []string{"knight.exe"},
		InstallExes: []string{"knight.exe", "unitycrashhandler64.exe"},
	})
	if !slices.Equal(g.InstallExes, []string{"knight.exe", "unitycrashhandler64.exe"}) {
		t.Errorf("InstallExes = %v, want the candidate's list", g.InstallExes)
	}
	// 安装目录里翻到的名字不并进 ExeNames：按名字认会被别家软件的同名进程冒充。
	if !slices.Equal(g.ExeNames, []string{"knight.exe"}) {
		t.Errorf("ExeNames = %v, found names must not be mixed in", g.ExeNames)
	}

	// 候选没有带来安装目录时，已有的不清掉。
	mergeInto(&g, scanCandidate(""))
	if len(g.InstallExes) != 2 {
		t.Errorf("InstallExes = %v, the known list should stay when the candidate has none", g.InstallExes)
	}
}
