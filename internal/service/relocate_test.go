package service

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 旧条目原来指着只有日志的目录，嗅探后来在安装目录里找到了真正的存档文件夹：
// 刷新时认领旧条目改路径，别多出一个重名游戏。
func TestRelocateAutoGameToInstallSaveDir(t *testing.T) {
	oldPath := `C:\Users\x\AppData\LocalLow\Vendor\Game`
	newPath := `C:\Games\Game\Records`
	lib := store.Library{Games: []store.Game{{
		ID: "g1", Name: "Game", Path: oldPath, Source: store.SourceAuto, InstallDir: `C:\Games\Game`,
		ExeNames: []string{"game.exe"},
	}}}
	c := scan.Candidate{
		Name: "Game", Path: newPath, Kind: "unity", Trusted: true, InstallDir: `C:\Games\Game`,
		ExeNames: []string{"game.exe"}, MovedFrom: []string{oldPath},
	}
	if added := absorbCandidate(&lib, c); added {
		t.Fatalf("should claim the old entry, not add a new game")
	}
	if len(lib.Games) != 1 || lib.Games[0].Path != newPath {
		t.Fatalf("games = %+v, want one game at the new path", lib.Games)
	}
	if lib.Games[0].ID != "g1" || len(lib.Games[0].ExeNames) != 1 {
		t.Errorf("old entry details lost: %+v", lib.Games[0])
	}
	if !slices.Contains(lib.Games[0].PrevPaths, oldPath) {
		t.Errorf("PrevPaths = %v, want old path recorded", lib.Games[0].PrevPaths)
	}
}

// 用户移除过的旧目录不能再被加回来。
func TestRelocateHonoursIgnoredOldPath(t *testing.T) {
	oldPath := `C:\Users\x\AppData\LocalLow\Vendor\Game`
	lib := store.Library{Ignored: []string{scan.NormPath(oldPath)}}
	c := scan.Candidate{
		Name: "Game", Path: `C:\Games\Game\Records`, InstallDir: `C:\Games\Game`,
		MovedFrom: []string{oldPath},
	}
	if added := absorbCandidate(&lib, c); added || len(lib.Games) != 0 {
		t.Errorf("ignored old path should not come back: added=%v games=%v", added, lib.Games)
	}
}

// 用户手动改过存档目录的条目：按旧路径扫出的候选不再建重复条目，路径也不被改回去。
func TestCandidateOnUserAbandonedPathIsDropped(t *testing.T) {
	oldPath := `C:\Users\x\AppData\LocalLow\Vendor\Game`
	lib := store.Library{Games: []store.Game{{
		ID: "g1", Name: "Game", Path: `C:\Games\Game\game_data`, Source: store.SourceAuto,
		PrevPaths: []string{oldPath},
	}}}
	c := scan.Candidate{Name: "Game", Path: oldPath, Kind: "unity", Trusted: true}
	if added := absorbCandidate(&lib, c); added || len(lib.Games) != 1 {
		t.Fatalf("abandoned old path should not create a duplicate: added=%v games=%v", added, lib.Games)
	}
	if lib.Games[0].Path != `C:\Games\Game\game_data` {
		t.Errorf("user-edited path changed: %+v", lib.Games[0])
	}
}

// 手动把存档目录指到正确位置后，刷新不再按旧目录建出一条重复的游戏。
func TestSetGameSaveDirSurvivesRefresh(t *testing.T) {
	f := newFixture(t)
	oldDir := filepath.Join(f.roots.LocalLow, "WAKUWAKU", "Massage Shop")
	f.write(filepath.Join(oldDir, "Player.log"), "log")
	f.write(filepath.Join(oldDir, "slot1.sav"), "save")
	newDir := filepath.Join(f.home, "install", "MassageShop_Data", "game_data")
	f.write(filepath.Join(newDir, "storage_index.es3"), "idx")
	f.write(filepath.Join(newDir, "user_data0.es3"), "v")

	if _, err := f.svc.store.AddGame(store.Game{
		ID: "g1", Name: "Massage Shop", Path: oldDir, Source: store.SourceAuto,
		Slots: store.DefaultSlots(), Snapshots: []store.Snapshot{},
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetGameSaveDir("g1", newDir); err != nil {
		t.Fatal(err)
	}
	lib := f.svc.store.Library()
	if len(lib.Games) != 1 || lib.Games[0].Path != newDir {
		t.Fatalf("path = %q, want %q", lib.Games[0].Path, newDir)
	}
	if !slices.Contains(lib.Games[0].PrevPaths, oldDir) {
		t.Errorf("PrevPaths = %v, want the old dir in there", lib.Games[0].PrevPaths)
	}
	res, err := f.svc.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	games, err := f.svc.ListGames()
	if err != nil {
		t.Fatal(err)
	}
	if len(games) != 1 || games[0].Path != newDir {
		t.Fatalf("after refresh: %d games, first path %q, added %d; want one game still at %q",
			len(games), games[0].Path, res.Added, newDir)
	}
}

// 手动把存档目录改回以前放弃过的路径：旧路径名单里不留当前路径的重复项。
func TestSetGameSaveDirBackToOldPathKeepsPrevPathsClean(t *testing.T) {
	f := newFixture(t)
	a := filepath.Join(f.home, "a")
	b := filepath.Join(f.home, "b")
	f.write(filepath.Join(a, "slot1.sav"), "save")
	f.write(filepath.Join(b, "slot1.sav"), "save")
	if _, err := f.svc.store.AddGame(store.Game{
		ID: "g1", Name: "Game", Path: a, Source: store.SourceAuto,
		Slots: store.DefaultSlots(), Snapshots: []store.Snapshot{},
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetGameSaveDir("g1", b); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetGameSaveDir("g1", a); err != nil {
		t.Fatal(err)
	}
	g, ok := f.svc.store.Library().Find("g1")
	if !ok {
		t.Fatal("game g1 missing")
	}
	if g.Path != a || slices.Contains(g.PrevPaths, a) || !slices.Contains(g.PrevPaths, b) {
		t.Errorf("path=%q prevPaths=%v, want path %q with only %q in PrevPaths", g.Path, g.PrevPaths, a, b)
	}
}

// 候选阶段不知道安装目录的游戏（安装目录是刷新时按名字猜出来的）：填完安装目录后，
// 没有真存档的条目也要迁到安装目录里的存档文件夹，旧路径记进 PrevPaths。
func TestRelocateToInstallSavesByGuessedInstallDir(t *testing.T) {
	f := newFixture(t)
	oldDir := filepath.Join(f.roots.LocalLow, "WAKUWAKU", "Massage Shop")
	f.write(filepath.Join(oldDir, "Player.log"), "log")
	install := filepath.Join(f.home, "install", "MassageShop")
	f.write(filepath.Join(install, "MassageShop_Data", "game_data", "storage_index.es3"), "idx")
	f.write(filepath.Join(install, "MassageShop_Data", "game_data", "user_data0.es3"), "v")

	lib := store.Library{Games: []store.Game{{
		ID: "g1", Name: "Massage Shop", Path: oldDir, Source: store.SourceAuto,
		InstallDir: install, Slots: store.DefaultSlots(),
	}}}
	relocateToInstallSaves(lib.Games, &saveEvidence{cache: map[string]bool{}})
	want := filepath.Join(install, "MassageShop_Data", "game_data")
	if lib.Games[0].Path != want {
		t.Fatalf("path = %q, want %q", lib.Games[0].Path, want)
	}
	if !slices.Contains(lib.Games[0].PrevPaths, oldDir) {
		t.Errorf("PrevPaths = %v, want the old dir in there", lib.Games[0].PrevPaths)
	}
	if !lib.Games[0].Trusted {
		t.Error("relocated game should be trusted")
	}
	// 已经有真存档的不能被迁走。
	lib.Games[0].Path = oldDir
	lib.Games[0].PrevPaths = nil
	f.write(filepath.Join(oldDir, "slot1.sav"), "save")
	relocateToInstallSaves(lib.Games, &saveEvidence{cache: map[string]bool{}})
	if lib.Games[0].Path != oldDir {
		t.Errorf("game with real saves moved: %+v", lib.Games[0])
	}
}

// Yakuzarogue 这种：LocalLow 里只有日志，存档在安装目录的 *_Data\GameData；
// 刷新时迁到 GameData，旧路径进 PrevPaths。
func TestRelocateToInstallUnityGameDataBinSaves(t *testing.T) {
	f := newFixture(t)
	oldDir := filepath.Join(f.roots.LocalLow, "DefaultCompany", "Yakuzarogue")
	f.write(filepath.Join(oldDir, "Player.log"), "log")
	install := filepath.Join(f.home, "install", "Yakuzarogue")
	f.write(filepath.Join(install, "Yakuzarogue.exe"), "exe")
	data := filepath.Join(install, "Yakuzarogue_Data", "GameData")
	f.write(filepath.Join(data, "GlobalSave.bin"), "global")
	for i := 1; i <= 7; i++ {
		f.write(filepath.Join(data, "PlayerSave", fmt.Sprintf("PlayerSave%d.bin", i)), "save")
	}
	lib := store.Library{Games: []store.Game{{
		ID: "g1", Name: "Yakuzarogue", Path: oldDir, Source: store.SourceAuto,
		InstallDir: install, Slots: store.DefaultSlots(),
	}}}
	relocateToInstallSaves(lib.Games, &saveEvidence{cache: map[string]bool{}})
	if lib.Games[0].Path != data {
		t.Fatalf("path = %q, want %q", lib.Games[0].Path, data)
	}
	if !slices.Contains(lib.Games[0].PrevPaths, oldDir) {
		t.Errorf("PrevPaths = %v, want the old dir in there", lib.Games[0].PrevPaths)
	}
	if !lib.Games[0].Trusted {
		t.Error("relocated game should be trusted")
	}
}

// 旧条目原来叫 exe 名、指着只有日志的 LocalLow 目录：刷新时迁到安装目录的 GameData，
// 并改用安装目录的中文标题，列表里才认得出这款游戏。
func TestRefreshRenamesUnityGameFromInstallTitle(t *testing.T) {
	f := newFixture(t)
	const title = "極道無頼EX女警・鮎川光_処女が変態に変わる分かれ道"
	oldDir := filepath.Join(f.roots.LocalLow, "DefaultCompany", "Yakuzarogue")
	f.write(filepath.Join(oldDir, "Player.log"), "log")
	install := filepath.Join(f.home, "install", title)
	f.write(filepath.Join(install, "Yakuzarogue.exe"), "exe")
	data := filepath.Join(install, "Yakuzarogue_Data", "GameData")
	f.write(filepath.Join(data, "GlobalSave.bin"), "global")
	for i := 1; i <= 7; i++ {
		f.write(filepath.Join(data, "PlayerSave", fmt.Sprintf("PlayerSave%d.bin", i)), "save")
	}
	f.svc.guessDirs = func() []scan.DirGuess {
		return []scan.DirGuess{{Key: scan.NormName(title), Path: install, Exes: []string{"yakuzarogue"}}}
	}
	if _, err := f.svc.store.AddGame(store.Game{
		ID: "g1", Name: "Yakuzarogue", Path: oldDir, Source: store.SourceAuto,
		Slots: store.DefaultSlots(), Snapshots: []store.Snapshot{},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	raw, ok := f.svc.store.Library().Find("g1")
	if !ok {
		t.Fatal("game g1 missing")
	}
	if raw.Name != title || raw.NameEdited {
		t.Errorf("name = %q edited = %v, want %q and not edited", raw.Name, raw.NameEdited, title)
	}
	if raw.Path != data || !slices.Contains(raw.PrevPaths, oldDir) {
		t.Errorf("path = %q prevPaths = %v, want %q with %q in PrevPaths", raw.Path, raw.PrevPaths, data, oldDir)
	}
}

// 手动添加的条目不被自动认领。
func TestRelocateDoesNotTakeManualGame(t *testing.T) {
	oldPath := `C:\Games\Game\Records`
	lib := store.Library{Games: []store.Game{{
		ID: "manual", Name: "Game", Path: oldPath, Source: store.SourceManual, InstallDir: `C:\Games\Game`,
	}}}
	c := scan.Candidate{Name: "Game", Path: `C:\Users\x\Other`, MovedFrom: []string{oldPath}}
	if added := absorbCandidate(&lib, c); added {
		// 路径没有匹配的自动条目，又不允许认领手动条目，这里会新增一个，
		// 但不能改动原来那条手动记录。
	}
	// 这里只确认手动条目没被改路径。
	if len(lib.Games) < 1 || lib.Games[0].ID != "manual" || lib.Games[0].Path != oldPath {
		t.Errorf("manual game should stay untouched: %+v", lib.Games)
	}
}
