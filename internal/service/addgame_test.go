package service

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

// unityGameFolder 造一个 Unity 游戏文件夹：主程序、数据目录和 app.info。
func (f fixture) unityGameFolder(name, company, product string) string {
	f.t.Helper()
	dir := filepath.Join(f.home, "games", name)
	f.write(filepath.Join(dir, name+".exe"), "exe")
	f.write(filepath.Join(dir, name+"_Data", "app.info"), company+"\n"+product+"\n")
	f.write(filepath.Join(dir, name+"_Data", "globalgamemanagers"), "data")
	return dir
}

// Unity 游戏的存档在用户目录（AppData\LocalLow\公司\产品）里：弹窗默认就把存档目录指到那里，
// 而不是游戏文件夹。
func TestInspectGameFolderFindsUnitySavesInUserDir(t *testing.T) {
	f := newFixture(t)
	dir := f.unityGameFolder("CoolGame", "Studio", "Cool Game")
	saveDir := filepath.Join(f.roots.LocalLow, "Studio", "Cool Game")
	f.write(filepath.Join(saveDir, "slot1.dat"), "save")

	info, err := f.svc.InspectGameFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Dir != dir || info.LaunchExe != "CoolGame.exe" || info.Guess {
		t.Errorf("dir=%q launchExe=%q guess=%v, want the folder and CoolGame.exe picked by name", info.Dir, info.LaunchExe, info.Guess)
	}
	if !slices.Equal(info.Exes, []string{"CoolGame.exe"}) {
		t.Errorf("exes = %v", info.Exes)
	}
	if info.SaveDir != saveDir || info.SaveDirFrom != SaveDirFromUser {
		t.Errorf("saveDir=%q from=%q, want %s from user dir", info.SaveDir, info.SaveDirFrom, saveDir)
	}
	if len(info.SaveDirs) != 1 || info.SaveDirs[0].Path != saveDir || info.SaveDirs[0].From != SaveDirFromUser {
		t.Errorf("saveDirs = %+v", info.SaveDirs)
	}
	if info.TooLarge || info.SaveDirBytes <= 0 {
		t.Errorf("tooLarge=%v bytes=%d, want a small non-empty dir", info.TooLarge, info.SaveDirBytes)
	}
}

// 存档在游戏文件夹自己的子目录里（RPG Maker 的 www\save 这类）：默认指到那个子目录。
func TestInspectGameFolderFindsSavesInsideFolder(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.home, "games", "Knight Quest")
	f.write(filepath.Join(dir, "Game.exe"), "exe")
	f.write(filepath.Join(dir, "www", "package.json"), "{}")
	f.write(filepath.Join(dir, "www", "js", "rpg_core.js"), "js")
	f.write(filepath.Join(dir, "www", "save", "File1.rpgsave"), "save")

	info, err := f.svc.InspectGameFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "www", "save")
	if info.SaveDir != want || info.SaveDirFrom != SaveDirFromInstall {
		t.Errorf("saveDir=%q from=%q, want %s from install dir", info.SaveDir, info.SaveDirFrom, want)
	}
	// 只有一个能启动的程序，名字对不上也不用问。
	if info.LaunchExe != "Game.exe" || info.Guess {
		t.Errorf("launchExe=%q guess=%v", info.LaunchExe, info.Guess)
	}
}

// 用户目录里只有日志不算存档；别处也没找到时，存档目录先拿游戏文件夹本身。
func TestInspectGameFolderFallsBackToFolder(t *testing.T) {
	f := newFixture(t)
	dir := f.unityGameFolder("Uraroji", "DefaultCompany", "URJJ")
	f.write(filepath.Join(f.roots.LocalLow, "DefaultCompany", "URJJ", "Player.log"), "log")

	info, err := f.svc.InspectGameFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.SaveDir != dir || info.SaveDirFrom != SaveDirFromFolder || len(info.SaveDirs) != 0 {
		t.Errorf("saveDir=%q from=%q saveDirs=%v, want the game folder itself with no candidates",
			info.SaveDir, info.SaveDirFrom, info.SaveDirs)
	}
	// 回退到游戏文件夹本身时不去数整个游戏目录的大小，免得大游戏把弹窗卡住。
	if info.SaveDirBytes != 0 || info.TooLarge {
		t.Errorf("bytes=%d tooLarge=%v, want 0 and false when falling back to the game folder", info.SaveDirBytes, info.TooLarge)
	}
	// app.info 里的名字带路径符号时不能拼到用户目录外面去。
	f.write(filepath.Join(dir, "Uraroji_Data", "app.info"), "Studio\n..\\..\\elsewhere\n")
	if _, err := f.svc.InspectGameFolder(dir); err != nil {
		t.Fatal(err)
	}
}

func TestInspectGameFolderRejectsMissingDir(t *testing.T) {
	f := newFixture(t)
	for _, p := range []string{"", "relative\\game", filepath.Join(f.home, "nope")} {
		if _, err := f.svc.InspectGameFolder(p); err == nil {
			t.Errorf("InspectGameFolder(%q) should fail", p)
		}
	}
}

// 点「添加」：游戏文件夹同时是安装目录，能启动；启动程序按弹窗里选的记。
// 哪里都没找到存档时，存档目录先拿游戏文件夹本身。
func TestAddGameFromFolder(t *testing.T) {
	f := newFixture(t)
	dir := f.unityGameFolder("CoolGame", "Studio", "Cool Game")

	res, err := f.svc.AddGameFromFolder(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Existed {
		t.Error("a fresh folder should be a new entry")
	}
	if res.FilledInstallDir || res.FilledLaunchExe {
		t.Errorf("fresh add filledInstall=%v filledLaunch=%v, want both false", res.FilledInstallDir, res.FilledLaunchExe)
	}
	g := res.Game
	if g.Path != dir || g.InstallDir != dir || g.InstallState != InstallYes || !g.CanLaunch || g.Source != store.SourceManual {
		t.Errorf("path=%q installDir=%q state=%q canLaunch=%v source=%q",
			g.Path, g.InstallDir, g.InstallState, g.CanLaunch, g.Source)
	}
	if res.SaveDirFrom != SaveDirFromFolder {
		t.Errorf("saveDirFrom = %q, want %q", res.SaveDirFrom, SaveDirFromFolder)
	}
	stored, _ := f.svc.store.Library().Find(g.ID)
	if stored.Kind != "unity" || stored.LaunchExe != "" || !slices.Equal(stored.InstallExes, []string{"coolgame.exe"}) {
		t.Errorf("kind=%q launchExe=%q installExes=%v", stored.Kind, stored.LaunchExe, stored.InstallExes)
	}

	// 同一个文件夹再加一次、这回选了启动程序：不另建一条，只把启动程序记下。
	res, err = f.svc.AddGameFromFolder(dir, "CoolGame.exe", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Existed || res.Game.ID != g.ID {
		t.Fatalf("the same folder again should reuse the entry: existed=%v id=%q want %q", res.Existed, res.Game.ID, g.ID)
	}
	if !res.FilledLaunchExe || res.FilledInstallDir {
		t.Errorf("filledLaunch=%v filledInstall=%v, want only the launch exe filled", res.FilledLaunchExe, res.FilledInstallDir)
	}
	if stored, _ = f.svc.store.Library().Find(g.ID); stored.LaunchExe != "CoolGame.exe" {
		t.Errorf("launchExe = %q, want CoolGame.exe", stored.LaunchExe)
	}
	if games, _ := f.svc.ListGames(); len(games) != 1 {
		t.Errorf("games = %d, want 1", len(games))
	}

	// 不存在的启动程序不收。
	if _, err := f.svc.AddGameFromFolder(dir, "nope.exe", ""); err == nil || !strings.Contains(err.Error(), "nope.exe") {
		t.Errorf("an unknown launcher should fail, got %v", err)
	}
}

// 同一个存档目录再加一次时，弹窗默认猜的启动程序不能覆盖玩家之前已经指定过的那个。
func TestAddGameFromFolderKeepsExistingLaunchExe(t *testing.T) {
	f := newFixture(t)
	dir := f.unityGameFolder("CoolGame", "Studio", "Cool Game")
	f.write(filepath.Join(dir, "other.exe"), "exe")

	res, err := f.svc.AddGameFromFolder(dir, "CoolGame.exe", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Existed {
		t.Error("a fresh folder should be a new entry")
	}
	g := res.Game
	if stored, _ := f.svc.store.Library().Find(g.ID); stored.LaunchExe != "CoolGame.exe" {
		t.Fatalf("launchExe = %q, want CoolGame.exe", stored.LaunchExe)
	}

	// 再拖一次同一文件夹、弹窗里选了另一个 exe：条目和已有的启动程序都不动。
	res, err = f.svc.AddGameFromFolder(dir, "other.exe", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Existed || res.Game.ID != g.ID {
		t.Fatalf("the same folder again should reuse the entry: existed=%v id=%q want %q", res.Existed, res.Game.ID, g.ID)
	}
	if res.FilledInstallDir || res.FilledLaunchExe {
		t.Errorf("filledInstall=%v filledLaunch=%v, want both false for a complete entry", res.FilledInstallDir, res.FilledLaunchExe)
	}
	if stored, _ := f.svc.store.Library().Find(g.ID); stored.LaunchExe != "CoolGame.exe" {
		t.Errorf("launchExe = %q, want the existing CoolGame.exe kept", stored.LaunchExe)
	}
	if games, _ := f.svc.ListGames(); len(games) != 1 {
		t.Errorf("games = %d, want 1", len(games))
	}
}

// 弹窗里玩家选了候选存档目录里的第二个：就用选中的那个，不是默认的第一个；不在候选里的目录不收。
func TestAddGameFromFolderUsesChosenSaveDir(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.home, "games", "Two Saves")
	f.write(filepath.Join(dir, "Game.exe"), "exe")
	first := filepath.Join(dir, "save")
	second := filepath.Join(dir, "saves")
	f.write(filepath.Join(first, "slot1.dat"), "a")
	f.write(filepath.Join(second, "slot1.dat"), "b")

	info, err := f.svc.InspectGameFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.SaveDirs) != 2 || info.SaveDirs[0].Path != first || info.SaveDirs[1].Path != second {
		t.Fatalf("saveDirs = %+v, want %s and %s", info.SaveDirs, first, second)
	}
	if info.SaveDir != first || info.SaveDirFrom != SaveDirFromInstall {
		t.Errorf("default saveDir=%q from=%q, want %s from install dir", info.SaveDir, info.SaveDirFrom, first)
	}

	res, err := f.svc.AddGameFromFolder(dir, "", second)
	if err != nil {
		t.Fatal(err)
	}
	if res.Game.Path != second {
		t.Errorf("path = %q, want the chosen %s", res.Game.Path, second)
	}
	if res.SaveDirFrom != SaveDirFromInstall {
		t.Errorf("saveDirFrom = %q, want %q", res.SaveDirFrom, SaveDirFromInstall)
	}
	if stored, _ := f.svc.store.Library().Find(res.Game.ID); stored.Path != second {
		t.Errorf("stored path = %q, want %s", stored.Path, second)
	}

	// 不在候选里、也不是游戏文件夹本身的目录不收。
	notCandidate := filepath.Join(dir, "misc")
	f.write(filepath.Join(notCandidate, "slot1.dat"), "c")
	if _, err := f.svc.AddGameFromFolder(dir, "", notCandidate); err == nil || !strings.Contains(err.Error(), "候选存档目录") {
		t.Errorf("a directory that is not a candidate should fail, got %v", err)
	}
}

// 玩家把存档目录选成游戏文件夹本身也收：即使找到了候选，也按 folder 记。
func TestAddGameFromFolderAcceptsFolderAsChosenSaveDir(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.home, "games", "Two Saves")
	f.write(filepath.Join(dir, "Game.exe"), "exe")
	f.write(filepath.Join(dir, "save", "slot1.dat"), "a")

	res, err := f.svc.AddGameFromFolder(dir, "", dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Game.Path != dir || res.SaveDirFrom != SaveDirFromFolder {
		t.Errorf("path=%q saveDirFrom=%q, want the game folder itself from %q", res.Game.Path, res.SaveDirFrom, SaveDirFromFolder)
	}
}

// 存档在别处（比如用户目录）时，不用玩家填，自己就找得到：安装目录是游戏文件夹，存档目录是找到的那个。
func TestAddGameFromFolderFindsSaveDirItself(t *testing.T) {
	f := newFixture(t)
	dir := f.unityGameFolder("CoolGame", "Studio", "Cool Game")
	saveDir := filepath.Join(f.roots.LocalLow, "Studio", "Cool Game")
	f.write(filepath.Join(saveDir, "slot1.dat"), "save")

	res, err := f.svc.AddGameFromFolder(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Game.Path != saveDir || res.Game.InstallDir != dir || !res.Game.CanLaunch {
		t.Errorf("path=%q installDir=%q canLaunch=%v", res.Game.Path, res.Game.InstallDir, res.Game.CanLaunch)
	}
	if res.SaveDirFrom != SaveDirFromUser {
		t.Errorf("saveDirFrom = %q, want %q", res.SaveDirFrom, SaveDirFromUser)
	}
	if _, err := os.Stat(saveDir); err != nil {
		t.Errorf("the save dir should be untouched: %v", err)
	}
}

// 同一个游戏文件夹已经加过、存档目录后来被玩家改到了别处：再加一次不另建一条，告诉玩家去详情页改位置。
func TestAddGameFromFolderRefusesSecondEntryForSameFolder(t *testing.T) {
	f := newFixture(t)
	dir := f.unityGameFolder("CoolGame", "Studio", "Cool Game")
	other := f.newSaveDir("别的位置", "v1")
	if _, err := f.svc.store.AddGame(store.Game{
		ID:         store.NewID(),
		Name:       "CoolGame",
		Path:       other,
		InstallDir: dir,
		Source:     store.SourceManual,
		Trusted:    true,
		ExeNames:   []string{},
		Slots:      store.DefaultSlots(),
		Snapshots:  []store.Snapshot{},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.AddGameFromFolder(dir, "", ""); err == nil || !strings.Contains(err.Error(), "已经加过") {
		t.Errorf("adding a folder that is already in the library should fail with a hint, got %v", err)
	}
	if games, _ := f.svc.ListGames(); len(games) != 1 {
		t.Errorf("games = %d, want 1", len(games))
	}
}
