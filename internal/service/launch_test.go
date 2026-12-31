package service

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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
		saveDir = f.newSaveDir(name+" 的存档", "save")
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

// addUntrustedLaunchGame 直接往库里塞一条「未确认」的游戏，绕过嗅探。
func (f fixture) addUntrustedLaunchGame(name, installDir, steamAppID string) GameView {
	f.t.Helper()
	g, err := f.svc.store.AddGame(store.Game{
		ID:         store.NewID(),
		Name:       name,
		Path:       f.newSaveDir(name+" 的存档", "save"),
		Source:     store.SourceAuto,
		Trusted:    false,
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

// 从界面成功启动过的游戏自动变成「已确认」；启动失败的不能变。
func TestLaunchConfirmsUntrustedGame(t *testing.T) {
	f := newFixture(t)
	started := 0
	f.svc.startProc = func(string, string) error { started++; return nil }
	var opened string
	f.svc.openURL = func(url string) error { opened = url; return nil }
	dir := filepath.Join(f.home, "games", "没认出来的游戏")
	f.write(filepath.Join(dir, "game.exe"), "exe")

	// 直接运行 exe：启动成功后确认。
	g := f.addUntrustedLaunchGame("没认出来的游戏", dir, "")
	if g.Trusted {
		t.Fatal("the game should start out untrusted")
	}
	if res, err := f.svc.LaunchGame(g.ID); err != nil || !res.Launched {
		t.Fatalf("LaunchGame = %+v, %v", res, err)
	}
	if got := f.get(g.ID); !got.Trusted {
		t.Error("a game that launched should be confirmed")
	}

	// 走 Steam：协议交给系统后确认。
	s := f.addUntrustedLaunchGame("Steam 上的游戏", "", "123")
	if res, err := f.svc.LaunchGame(s.ID); err != nil || !res.ViaSteam {
		t.Fatalf("LaunchGame = %+v, %v", res, err)
	}
	if opened != "steam://rungameid/123" || !f.get(s.ID).Trusted {
		t.Errorf("opened = %q trusted = %v, want the game confirmed after Steam took the request", opened, f.get(s.ID).Trusted)
	}

	// exe 拉不起来：报错，不确认。
	f.svc.startProc = func(string, string) error { return errors.New("启动不了") }
	w := f.addUntrustedLaunchGame("拉不起来的游戏", dir, "")
	if _, err := f.svc.LaunchGame(w.ID); err == nil {
		t.Error("a failing start should be reported")
	}
	if f.get(w.ID).Trusted {
		t.Error("a game that failed to launch must stay unconfirmed")
	}

	// 不知道装在哪：报错，不确认，也不去拉进程。
	n := f.addUntrustedLaunchGame("不知道装在哪的游戏", "", "")
	if _, err := f.svc.LaunchGame(n.ID); err == nil {
		t.Error("launching without install info should fail")
	}
	if f.get(n.ID).Trusted || started != 1 {
		t.Errorf("trusted = %v started = %d, want unconfirmed and only the first game started", f.get(n.ID).Trusted, started)
	}

	// 之后重新嗅探也不会把它打回「未确认」。
	var merged store.Game
	merged.Trusted = f.get(g.ID).Trusted
	mergeInto(&merged, scan.Candidate{Trusted: false})
	if !merged.Trusted {
		t.Error("refreshing must not undo the confirmation")
	}
}

func TestLaunchGameViaSteam(t *testing.T) {
	f := newFixture(t)
	var opened string
	f.svc.openURL = func(url string) error { opened = url; return nil }
	g := f.addLaunchGame("空洞骑士", "", "", "760645")

	if res, err := f.svc.LaunchGame(g.ID); err != nil || !res.ViaSteam || !res.Launched {
		t.Fatalf("LaunchGame = %+v, %v", res, err)
	}
	if opened != "steam://rungameid/760645" {
		t.Errorf("opened = %q, want steam://rungameid/760645", opened)
	}
}

// 杂项按确切的词判断：只是名字带 crash 的正常主程序照常留着，
// 卸载器、崩溃上报器、安装器和运行库安装包仍被排除。
func TestLauncherCandidatesKeepsCrashNamedGame(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"CrashBandicoot.exe",
		"unins000.exe", "uninstall.exe", "uninstaller.exe",
		"UnityCrashHandler64.exe", "CrashReportClient.exe", "CrashSender.exe", "CrashpadHandler.exe",
		"vcredist_x64.exe", "setup.exe", "GameSetup.exe",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cands, err := launcherCandidates(dir, "Crash Bandicoot")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range cands {
		names = append(names, filepath.Base(c.path))
	}
	if !slices.Equal(names, []string{"CrashBandicoot.exe"}) {
		t.Errorf("candidates = %v, want only CrashBandicoot.exe", names)
	}
}

func TestLaunchGamePicksExe(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.home, "games", "My Cool Game")
	for _, name := range []string{"uninstall.exe", "UnityCrashHandler64.exe", "vcredist_x64.exe", "setup.exe"} {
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
	if res, err := f.svc.LaunchGame(g.ID); err != nil || !res.Launched || res.Guess {
		t.Fatalf("LaunchGame = %+v, %v", res, err)
	}
	if !started || startedPath != filepath.Join(dir, "MyCoolGame.exe") || startedDir != dir {
		t.Errorf("started=%v path=%q dir=%q, want MyCoolGame.exe in %s", started, startedPath, startedDir, dir)
	}

	// 名字都对不上、可选的又不止一个：不直接启动，把猜的那个（最大的 exe）和清单交上来等确认。
	other := filepath.Join(f.home, "games", "无名游戏")
	f.write(filepath.Join(other, "small.exe"), "x")
	f.write(filepath.Join(other, "huge.exe"), strings.Repeat("x", 4096))
	g2 := f.addLaunchGame("无名游戏", "", other, "")
	res, err := f.svc.LaunchGame(g2.ID)
	if err != nil {
		t.Fatalf("LaunchGame: %v", err)
	}
	if res.Launched || !res.Guess || res.Exe != "huge.exe" {
		t.Errorf("LaunchGame = %+v, want not launched, guessing huge.exe", res)
	}
	if !slices.Equal(res.Exes, []string{"huge.exe", "small.exe"}) {
		t.Errorf("Exes = %v, want every candidate with the most likely first", res.Exes)
	}
	if startedPath != filepath.Join(dir, "MyCoolGame.exe") {
		t.Errorf("started %q while waiting for the player, want nothing new started", startedPath)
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
	if _, err := f.svc.LaunchGame(g.ID); err == nil || started {
		t.Errorf("LaunchGame without install info: err=%v started=%v", err, started)
	}
	// 安装目录已经没了。
	gone := f.addLaunchGame("卸载过的", "", filepath.Join(f.home, "games", "gone"), "")
	if gone.CanLaunch {
		t.Error("a game whose install dir is gone should not be launchable")
	}
	if _, err := f.svc.LaunchGame(gone.ID); err == nil || started {
		t.Errorf("LaunchGame with a dead install dir: err=%v started=%v", err, started)
	}
	// 不存在的游戏。
	if _, err := f.svc.LaunchGame("no-such-id"); err == nil {
		t.Error("LaunchGame on an unknown id should fail")
	}
}

// 玩家指定过启动程序的一律运行它——名字明明对得上、玩家想换成加载器的，也以玩家为准。
func TestLaunchGameUsesPickedExe(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.home, "games", "My Cool Game")
	f.write(filepath.Join(dir, "MyCoolGame.exe"), "the one matching the name")
	f.write(filepath.Join(dir, "ModLoader.exe"), "loader")
	var startedPath string
	f.svc.startProc = func(exePath, _ string) error { startedPath = exePath; return nil }
	g := f.addLaunchGame("My Cool Game", "", dir, "")

	// LaunchChoices 只看不启动：现在会运行名字对得上的那个。
	choices, err := f.svc.LaunchChoices(g.ID)
	if err != nil {
		t.Fatalf("LaunchChoices: %v", err)
	}
	if choices.Launched || choices.Guess || choices.Picked || choices.Exe != "MyCoolGame.exe" {
		t.Errorf("LaunchChoices = %+v, want MyCoolGame.exe picked automatically", choices)
	}
	if !slices.Equal(choices.Exes, []string{"MyCoolGame.exe", "ModLoader.exe"}) || startedPath != "" {
		t.Errorf("Exes = %v started = %q, want both candidates and nothing started", choices.Exes, startedPath)
	}
	if got := f.get(g.ID).LaunchExe; got != "" {
		t.Errorf("LaunchExe = %q before anything was picked", got)
	}

	// 指定成加载器：名字大小写不敏感，按目录里实际的写法记；以后都运行它，视图里也看得到。
	if err := f.svc.SetLaunchExe(g.ID, "modloader.exe"); err != nil {
		t.Fatalf("SetLaunchExe: %v", err)
	}
	if got := f.get(g.ID).LaunchExe; got != "ModLoader.exe" {
		t.Errorf("LaunchExe = %q, want the name as it is on disk", got)
	}
	if choices, err = f.svc.LaunchChoices(g.ID); err != nil || !choices.Picked || choices.Exe != "ModLoader.exe" {
		t.Errorf("LaunchChoices = %+v, %v, want the picked ModLoader.exe", choices, err)
	}
	res, err := f.svc.LaunchGame(g.ID)
	if err != nil || !res.Launched || !res.Picked || startedPath != filepath.Join(dir, "ModLoader.exe") {
		t.Errorf("LaunchGame = %+v, %v started %q, want the picked exe", res, err, startedPath)
	}

	// 指定的程序不在了（游戏更新换过名字）：回到自动判断，不当成猜的。
	os.Remove(filepath.Join(dir, "ModLoader.exe"))
	if choices, err = f.svc.LaunchChoices(g.ID); err != nil || choices.Picked || choices.Guess || choices.Exe != "MyCoolGame.exe" {
		t.Errorf("LaunchChoices = %+v, %v, want automatic MyCoolGame.exe again", choices, err)
	}

	// 传空串清掉：回到自动判断。
	f.write(filepath.Join(dir, "ModLoader.exe"), "loader")
	if err := f.svc.SetLaunchExe(g.ID, ""); err != nil {
		t.Fatalf("clearing SetLaunchExe: %v", err)
	}
	if got := f.get(g.ID).LaunchExe; got != "" {
		t.Errorf("LaunchExe = %q after clearing", got)
	}

	// 顶层没有的、安装器之类的，都不能指定。
	f.write(filepath.Join(dir, "unins000.exe"), "uninstaller")
	for _, exe := range []string{"nope.exe", "unins000.exe"} {
		if err := f.svc.SetLaunchExe(g.ID, exe); err == nil {
			t.Errorf("SetLaunchExe(%q) should fail", exe)
		}
	}
	if got := f.get(g.ID).LaunchExe; got != "" {
		t.Errorf("LaunchExe = %q after rejected picks", got)
	}
	// Steam 游戏交给 Steam 启动，没有可选的程序。
	s := f.addLaunchGame("Steam 上的游戏", "", dir, "123")
	if choices, err := f.svc.LaunchChoices(s.ID); err != nil || !choices.ViaSteam || len(choices.Exes) != 0 {
		t.Errorf("LaunchChoices = %+v, %v, want via Steam without exes", choices, err)
	}
}

// 名字对不上、可选的又不止一个时先问玩家；玩家选了就记下来，以后不再问。
// 只有一个可选的程序时没什么可选的，不问，直接运行。
// a、b、c 这么短的 exe 名不算和「AAA Smoke」对得上，不然 a 会因为是游戏名的一部分被直接运行。
func TestLaunchGameAsksBeforeGuessing(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.home, "games", "AAA Smoke")
	f.write(filepath.Join(dir, "a.exe"), "x")
	f.write(filepath.Join(dir, "b.exe"), "xxxx")
	f.write(filepath.Join(dir, "c.exe"), "xx")
	started := 0
	var startedPath string
	f.svc.startProc = func(exePath, _ string) error { started++; startedPath = exePath; return nil }
	g := f.addUntrustedLaunchGame("AAA Smoke", dir, "")

	res, err := f.svc.LaunchGame(g.ID)
	if err != nil {
		t.Fatalf("LaunchGame: %v", err)
	}
	if res.Launched || !res.Guess || res.Exe != "b.exe" || started != 0 {
		t.Errorf("LaunchGame = %+v started = %d, want nothing started and the biggest exe b.exe as the guess", res, started)
	}
	if !slices.Equal(res.Exes, []string{"b.exe", "c.exe", "a.exe"}) {
		t.Errorf("Exes = %v, want every candidate with the most likely first", res.Exes)
	}
	// 没启动就不算「已确认」。
	if f.get(g.ID).Trusted {
		t.Error("a game that only got a guess must stay unconfirmed")
	}

	// 玩家选了最小的那个：记下来，直接启动；以后都运行它，不再问。
	if err := f.svc.SetLaunchExe(g.ID, "a.exe"); err != nil {
		t.Fatalf("SetLaunchExe: %v", err)
	}
	if res, err = f.svc.LaunchGame(g.ID); err != nil || !res.Launched || res.Guess || !res.Picked {
		t.Errorf("LaunchGame = %+v, %v, want the picked exe launched without asking", res, err)
	}
	if started != 1 || startedPath != filepath.Join(dir, "a.exe") {
		t.Errorf("started = %d %q, want a.exe once", started, startedPath)
	}
	if !f.get(g.ID).Trusted {
		t.Error("a game that launched should be confirmed")
	}

	// 只有一个可选的程序：直接运行。
	single := filepath.Join(f.home, "games", "单个程序")
	f.write(filepath.Join(single, "Game.exe"), "x")
	s := f.addLaunchGame("单个程序", "", single, "")
	if res, err = f.svc.LaunchGame(s.ID); err != nil || !res.Launched || res.Guess || started != 2 {
		t.Errorf("LaunchGame = %+v, %v started = %d, want the only candidate launched without asking", res, err, started)
	}
}

// 名字像不像：全名相等最像；互为一部分也算，但短的那个得不少于 4 个字符，
// 免得 ar、a 这种碰巧是别的名字的一部分。
func TestNameMatch(t *testing.T) {
	for _, c := range []struct {
		have, want string
		score      int
	}{
		{"mycoolgame", "mycoolgame", 2},
		{"hollowknight", "hollowknightdeluxe", 1}, // exe 名是游戏名的一部分
		{"stardewvalley", "stardew", 1},           // 游戏名是 exe 名的一部分
		{"a", "aaasmoke", 0},                      // 单个字母不算
		{"ar", "mario", 0},
		{"", "mario", 0},
		{"bigtool", "mycoolgame", 0},
	} {
		if got := nameMatch(c.have, c.want); got != c.score {
			t.Errorf("nameMatch(%q, %q) = %d, want %d", c.have, c.want, got, c.score)
		}
	}
}

func TestViewInstallState(t *testing.T) {
	f := newFixture(t)

	// 有安装目录且还在：已安装、能启动。
	live := f.addLaunchGame("装着的", "", filepath.Join(f.home, "games", "live"), "")
	f.write(filepath.Join(f.home, "games", "live", "game.exe"), "exe")
	live = f.get(live.ID)
	if live.InstallState != InstallYes || !live.CanLaunch {
		t.Errorf("live install: state=%q canLaunch=%v, want installed and launchable", live.InstallState, live.CanLaunch)
	}

	// 安装目录没了、存档还在：未安装。
	dead := f.addLaunchGame("卸载过的", "", filepath.Join(f.home, "games", "dead"), "")
	dead = f.get(dead.ID)
	if dead.InstallState != InstallNo || dead.CanLaunch {
		t.Errorf("dead install: state=%q canLaunch=%v, want uninstalled and not launchable", dead.InstallState, dead.CanLaunch)
	}

	// 没有任何安装线索、存档目录还在：不知道装没装，不能当成已安装。
	manual := f.add(f.newSaveDir("手动游戏", "save"))
	if manual.Present != true || manual.InstallState != InstallUnknown {
		t.Errorf("no install info: present=%v state=%q, want unknown", manual.Present, manual.InstallState)
	}
	if manual.CanLaunch {
		t.Error("a manual game without install info should not be launchable")
	}

	// Steam 的安装清单里有它：算装着，启动交给 Steam。
	steam := f.addLaunchGame("Steam 游戏", "", "", "12345")
	steam = f.get(steam.ID)
	if steam.InstallState != InstallYes || !steam.CanLaunch {
		t.Errorf("steam game: state=%q canLaunch=%v, want installed and launchable", steam.InstallState, steam.CanLaunch)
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
	if got.InstallDir != dir || got.InstallState != InstallYes || !got.CanLaunch {
		t.Errorf("state=%q canLaunch=%v installDir=%q, want installed, launchable, %s", got.InstallState, got.CanLaunch, got.InstallDir, dir)
	}
	// 目录里的 exe 名跟着记下来，判断在不在运行时用得上。
	if stored, _ := f.svc.store.Library().Find(g.ID); !slices.Equal(stored.InstallExes, []string{"game.exe"}) {
		t.Errorf("InstallExes = %v, want the exes of the new dir", stored.InstallExes)
	}

	// 不存在的目录不能指定。
	if err := f.svc.SetInstallDir(g.ID, filepath.Join(f.home, "nope")); err == nil {
		t.Error("setting a nonexistent dir should fail")
	}
	// 清空：回到不知道装没装，启动不了。
	if err := f.svc.SetInstallDir(g.ID, ""); err != nil {
		t.Fatalf("clear SetInstallDir: %v", err)
	}
	got = f.get(g.ID)
	if got.InstallDir != "" || got.InstallState != InstallUnknown || got.CanLaunch {
		t.Errorf("after clearing: installDir=%q state=%q canLaunch=%v", got.InstallDir, got.InstallState, got.CanLaunch)
	}
	if stored, _ := f.svc.store.Library().Find(g.ID); stored.InstallExes == nil || len(stored.InstallExes) != 0 {
		t.Errorf("after clearing: InstallExes = %v, want an empty array", stored.InstallExes)
	}
}

// 存档目录自己就是游戏文件夹时（绿色版、解压即玩的游戏），它同时就是安装目录：
// 加进来就能启动，引擎也认得出。普通存档目录里没有主程序，不能拿它凑合。
func TestAddGameFolderIsInstallDir(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.home, "games", "小巷子里的秘密事情")
	f.write(filepath.Join(dir, "Uraroji.exe"), "exe")
	f.write(filepath.Join(dir, "Uraroji_Data", "globalgamemanagers"), "data")

	v := f.add(dir)
	if v.InstallDir != dir || v.InstallState != InstallYes || !v.CanLaunch {
		t.Errorf("installDir=%q state=%q canLaunch=%v, want the folder itself, installed and launchable",
			v.InstallDir, v.InstallState, v.CanLaunch)
	}
	if stored, _ := f.svc.store.Library().Find(v.ID); stored.Kind != "unity" ||
		!slices.Equal(stored.InstallExes, []string{"uraroji.exe"}) {
		t.Errorf("kind=%q installExes=%v, want unity and the folder's exes", stored.Kind, stored.InstallExes)
	}

	plain := f.add(f.newSaveDir("普通存档", "save"))
	if plain.InstallDir != "" || plain.InstallState != InstallUnknown || plain.CanLaunch {
		t.Errorf("plain save dir: installDir=%q state=%q canLaunch=%v, want no install dir",
			plain.InstallDir, plain.InstallState, plain.CanLaunch)
	}
}

// 以前加的这类条目没有安装目录（那时还不认）：下次嗅探补安装目录时就认出来，不用按名字猜。
func TestFillInstallDirsFromGameFolder(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.home, "games", "绿色游戏")
	f.write(filepath.Join(dir, "Game.exe"), "exe")
	f.write(filepath.Join(dir, "saves", "slot1.dat"), "save")
	g, err := f.svc.store.AddGame(store.Game{
		ID:        store.NewID(),
		Name:      "绿色游戏",
		Path:      dir,
		Source:    store.SourceManual,
		Trusted:   true,
		ExeNames:  []string{},
		Slots:     store.DefaultSlots(),
		Snapshots: []store.Snapshot{},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.Refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	got := f.get(g.ID)
	if got.InstallDir != dir || got.InstallState != InstallYes || !got.CanLaunch {
		t.Errorf("installDir=%q state=%q canLaunch=%v, want the save folder itself, installed and launchable",
			got.InstallDir, got.InstallState, got.CanLaunch)
	}
	if stored, _ := f.svc.store.Library().Find(g.ID); !slices.Contains(stored.InstallExes, "game.exe") {
		t.Errorf("InstallExes = %v, want game.exe in it", stored.InstallExes)
	}
}
