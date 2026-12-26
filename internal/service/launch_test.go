package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// scanCandidate 造一个只带安装目录的嗅探结果，测 mergeInto 用。
func scanCandidate(installDir string) scan.Candidate {
	return scan.Candidate{InstallDir: installDir, ExeNames: []string{}}
}

// addLaunchGame 直接往库里塞一条指定安装目录和 Steam ID 的游戏，绕过嗅探。
func (f fixture) addLaunchGame(name, saveDir, installDir, steamAppID string) GameView {
	f.t.Helper()
	if saveDir == "" {
		saveDir = f.newSaveDir(name + " 的存档", "save")
	}
	g, err := f.svc.store.AddGame(store.Game{
		ID:         store.NewID(),
		Name:       name,
		Path:       saveDir,
		Source:     store.SourceAuto,
		Trusted:    true,
		ExeNames:   []string{},
		InstallDir: installDir,
		SteamAppID: steamAppID,
		Slots:      store.DefaultSlots(),
		Snapshots:  []store.Snapshot{},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return f.get(g.ID)
}

func TestLaunchGameViaSteam(t *testing.T) {
	f := newFixture(t)
	var opened string
	f.svc.openURL = func(url string) error { opened = url; return nil }
	g := f.addLaunchGame("空洞骑士", "", "", "760645")

	if err := f.svc.LaunchGame(g.ID); err != nil {
		t.Fatalf("LaunchGame: %v", err)
	}
	if opened != "steam://rungameid/760645" {
		t.Errorf("opened = %q, want steam://rungameid/760645", opened)
	}
}

func TestLaunchGamePicksExe(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.home, "games", "My Cool Game")
	for _, name := range []string{"uninstall.exe", "UnityCrashHandler64.exe", "vcredist_x64.exe"} {
		f.write(filepath.Join(dir, name), "junk")
	}
	// 名字对得上的 exe 比「最大的」优先。
	f.write(filepath.Join(dir, "MyCoolGame.exe"), "the real one")
	f.write(filepath.Join(dir, "BigTool.exe"), strings.Repeat("x", 4096))

	var startedPath, startedDir string
	started := false
	f.svc.startProc = func(exePath, d string) error {
		started = true
		startedPath, startedDir = exePath, d
		return nil
	}
	g := f.addLaunchGame("My Cool Game", "", dir, "")
	if !g.CanLaunch {
		t.Fatal("a game with an existing install dir should be launchable")
	}
	if err := f.svc.LaunchGame(g.ID); err != nil {
		t.Fatalf("LaunchGame: %v", err)
	}
	if !started || startedPath != filepath.Join(dir, "MyCoolGame.exe") || startedDir != dir {
		t.Errorf("started=%v path=%q dir=%q, want MyCoolGame.exe in %s", started, startedPath, startedDir, dir)
	}

	// 名字都对不上时取最大的 exe。
	other := filepath.Join(f.home, "games", "无名游戏")
	f.write(filepath.Join(other, "small.exe"), "x")
	f.write(filepath.Join(other, "huge.exe"), strings.Repeat("x", 4096))
	g2 := f.addLaunchGame("无名游戏", "", other, "")
	if err := f.svc.LaunchGame(g2.ID); err != nil {
		t.Fatalf("LaunchGame: %v", err)
	}
	if startedPath != filepath.Join(other, "huge.exe") {
		t.Errorf("started %q, want the biggest exe huge.exe", startedPath)
	}
}

func TestLaunchGameErrors(t *testing.T) {
	f := newFixture(t)
	started := false
	f.svc.startProc = func(string, string) error { started = true; return nil }

	// 没有安装信息。
	g := f.addLaunchGame("手动加的", "", "", "")
	if g.CanLaunch {
		t.Error("a game without install info should not be launchable")
	}
	if err := f.svc.LaunchGame(g.ID); err == nil || started {
		t.Errorf("LaunchGame without install info: err=%v started=%v", err, started)
	}
	// 安装目录已经没了。
	gone := f.addLaunchGame("卸载过的", "", filepath.Join(f.home, "games", "gone"), "")
	if gone.CanLaunch {
		t.Error("a game whose install dir is gone should not be launchable")
	}
	if err := f.svc.LaunchGame(gone.ID); err == nil || started {
		t.Errorf("LaunchGame with a dead install dir: err=%v started=%v", err, started)
	}
	// 不存在的游戏。
	if err := f.svc.LaunchGame("no-such-id"); err == nil {
		t.Error("LaunchGame on an unknown id should fail")
	}
}

func TestViewInstalledFlags(t *testing.T) {
	f := newFixture(t)

	// 有安装目录且还在：已安装、能启动。
	live := f.addLaunchGame("装着的", "", filepath.Join(f.home, "games", "live"), "")
	f.write(filepath.Join(f.home, "games", "live", "game.exe"), "exe")
	live = f.get(live.ID)
	if !live.Installed || !live.CanLaunch {
		t.Errorf("live install: installed=%v canLaunch=%v, want true true", live.Installed, live.CanLaunch)
	}

	// 安装目录没了、存档还在：算未安装。
	dead := f.addLaunchGame("卸载过的", "", filepath.Join(f.home, "games", "dead"), "")
	dead = f.get(dead.ID)
	if dead.Installed || dead.CanLaunch {
		t.Errorf("dead install: installed=%v canLaunch=%v, want false false", dead.Installed, dead.CanLaunch)
	}

	// 手动添加、没有安装线索：拿存档目录在不在凑合判断，算已安装，但启动不了。
	manual := f.add(f.newSaveDir("手动游戏", "save"))
	if !manual.Installed {
		t.Error("a manual game with a present save dir should count as installed")
	}
	if manual.CanLaunch {
		t.Error("a manual game without install info should not be launchable")
	}
}

func TestMergeIntoReplacesDeadInstallDir(t *testing.T) {
	f := newFixture(t)
	dead := filepath.Join(f.home, "games", "old-place")
	fresh := filepath.Join(f.home, "games", "new-place")
	g := store.Game{InstallDir: dead}

	// 老目录不在了：换成候选里新找到的。
	mergeInto(&g, scanCandidate(fresh))
	if g.InstallDir != fresh {
		t.Errorf("InstallDir = %q, want the fresh one %q", g.InstallDir, fresh)
	}

	// 老目录还活着：不动。
	os.MkdirAll(dead, 0o755)
	g.InstallDir = dead
	mergeInto(&g, scanCandidate(fresh))
	if g.InstallDir != dead {
		t.Errorf("InstallDir = %q, the live one should stay", g.InstallDir)
	}
	// 候选没找到安装目录时也不能把老的清掉。
	mergeInto(&g, scanCandidate(""))
	if g.InstallDir != dead {
		t.Errorf("InstallDir = %q, should stay when the candidate has none", g.InstallDir)
	}
}

func TestFillInstallDirs(t *testing.T) {
	already := filepath.Join(t.TempDir(), "already-there")
	games := []store.Game{
		{ID: "1", Name: "My Cool Game"},
		{ID: "2", Name: "Holy Knight Ricca"},
		{ID: "3", Name: "Unity Game"},
		{ID: "4", Name: "已经有的", InstallDir: already},
	}
	guesses := []scan.DirGuess{
		{Key: scan.NormName("MyCoolGame"), Path: filepath.Join(`D:\Games`, "MyCoolGame")},
		// 全名对不上但唯一的包含关系也算。
		{Key: scan.NormName("Holy Knight Ricca Complete"), Path: filepath.Join(`D:\Games`, "Holy Knight Ricca Complete")},
		// Unity 的 <游戏>_Data 要往上退一级。
		{Key: scan.NormName("Unity Game_Data"), Path: filepath.Join(`D:\Games`, "UnityGame_Data")},
	}
	fillInstallDirs(games, guesses)

	if got := games[0].InstallDir; got != filepath.Join(`D:\Games`, "MyCoolGame") {
		t.Errorf("game 1 InstallDir = %q", got)
	}
	if got := games[1].InstallDir; got != filepath.Join(`D:\Games`, "Holy Knight Ricca Complete") {
		t.Errorf("game 2 InstallDir = %q", got)
	}
	if got := games[2].InstallDir; got != filepath.Join(`D:\Games`) {
		t.Errorf("game 3 InstallDir = %q, want the parent of *_Data", got)
	}
	if got := games[3].InstallDir; got != already {
		t.Errorf("game 4 InstallDir = %q, the existing one should stay", got)
	}

	// 对上好几个的不猜。
	two := []store.Game{{ID: "1", Name: "同名"}}
	fillInstallDirs(two, []scan.DirGuess{
		{Key: scan.NormName("同名"), Path: `C:\a`},
		{Key: scan.NormName("同名"), Path: `C:\b`},
	})
	if two[0].InstallDir != "" {
		t.Errorf("ambiguous matches should be skipped, got %q", two[0].InstallDir)
	}
}

func TestSetInstallDir(t *testing.T) {
	f := newFixture(t)
	g := f.add(f.newSaveDir("手动游戏", "save"))

	// 指定一个真实存在的目录：装没装和启动都跟它走。
	dir := filepath.Join(f.home, "games", "手动游戏")
	f.write(filepath.Join(dir, "game.exe"), "exe")
	if err := f.svc.SetInstallDir(g.ID, dir); err != nil {
		t.Fatalf("SetInstallDir: %v", err)
	}
	got := f.get(g.ID)
	if got.InstallDir != dir || !got.Installed || !got.CanLaunch {
		t.Errorf("installed=%v canLaunch=%v installDir=%q, want all set", got.Installed, got.CanLaunch, got.InstallDir)
	}

	// 不存在的目录不能指定。
	if err := f.svc.SetInstallDir(g.ID, filepath.Join(f.home, "nope")); err == nil {
		t.Error("setting a nonexistent dir should fail")
	}
	// 清空：退回按存档目录凑合判断，启动不了。
	if err := f.svc.SetInstallDir(g.ID, ""); err != nil {
		t.Fatalf("clear SetInstallDir: %v", err)
	}
	got = f.get(g.ID)
	if got.InstallDir != "" || !got.Installed || got.CanLaunch {
		t.Errorf("after clearing: installDir=%q installed=%v canLaunch=%v", got.InstallDir, got.Installed, got.CanLaunch)
	}
}
