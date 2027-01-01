package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 「移到游戏位置」：把一款游戏的本体文件夹一键搬进 common。

// 搬动全流程：文件和空文件夹齐全、旧文件夹删掉、安装目录和存档路径都改到新前缀；
// 搬之前做的备份，搬完之后还能恢复到新位置；重名的游戏排到 (2)。
func TestMoveInstallToGamesDir(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "elsewhere", "BraveGame")
	f.write(filepath.Join(install, "BraveGame.exe"), "exe")
	f.write(filepath.Join(install, "data", "core.dat"), "core")
	f.write(filepath.Join(install, "save", "slot1.dat"), "v1")
	if err := os.MkdirAll(filepath.Join(install, "mods", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	added, err := f.svc.AddGameFromFolder(install, "", "")
	if err != nil {
		t.Fatal(err)
	}
	g := added.Game
	back := f.backup(g)
	common := filepath.Join(f.svc.store.Root(), "common")

	res, err := f.svc.MoveInstallToGamesDir(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(common, "BraveGame")
	if res.Path != target || res.Warning != "" {
		t.Fatalf("result = path %q warning %q", res.Path, res.Warning)
	}
	// 文件和空文件夹都在新位置。
	if got := f.read(filepath.Join(target, "BraveGame.exe")); got != "exe" {
		t.Errorf("game exe holds %q", got)
	}
	if got := f.read(filepath.Join(target, "save", "slot1.dat")); got != "v1" {
		t.Errorf("save holds %q", got)
	}
	if info, err := os.Stat(filepath.Join(target, "mods", "empty")); err != nil || !info.IsDir() {
		t.Errorf("the empty folder must come along: %v", err)
	}
	// 旧文件夹删掉了。
	if _, err := os.Stat(install); !os.IsNotExist(err) {
		t.Errorf("the old folder should be gone, stat err = %v", err)
	}
	// 记录都改到新位置。
	got := f.get(g.ID)
	if got.InstallDir != target || got.Path != filepath.Join(target, "save") || !got.InGamesDir {
		t.Errorf("after the move: install %q save %q inGamesDir %v", got.InstallDir, got.Path, got.InGamesDir)
	}
	stored, ok := f.svc.store.Library().Find(g.ID)
	if !ok {
		t.Fatal("the game vanished from the index")
	}
	if !strings.EqualFold(strings.Join(stored.InstallExes, ","), "BraveGame.exe") {
		t.Errorf("installExes = %v", stored.InstallExes)
	}
	if !containsPath(stored.PrevPaths, filepath.Join(install, "save")) {
		t.Errorf("prevPaths = %v, want the old save path recorded", stored.PrevPaths)
	}
	// 备份还在原来的位置（搬的是游戏本体，不是备份）。
	if dir := f.snapDir(back.SnapshotID); !strings.HasPrefix(dir, f.svc.store.Root()) {
		t.Errorf("the snapshot moved to %s, want it to stay in the library", dir)
	}

	// 核心回归：搬之前做的备份，搬完之后还能恢复到新位置。
	f.write(filepath.Join(target, "save", "slot1.dat"), "changed")
	if _, err := f.svc.Restore(g.ID, back.SnapshotID); err != nil {
		t.Fatal(err)
	}
	if f.read(filepath.Join(target, "save", "slot1.dat")) != "v1" {
		t.Error("the pre-move backup did not come back at the new location")
	}

	// 重名的游戏排到 (2)。
	other := filepath.Join(f.home, "elsewhere", "BraveGame (2)")
	f.write(filepath.Join(other, "BraveGame.exe"), "exe")
	added2, err := f.svc.AddGameFromFolder(other, "", "")
	if err != nil {
		t.Fatal(err)
	}
	res2, err := f.svc.MoveInstallToGamesDir(added2.Game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(common, "BraveGame (2)"); res2.Path != want {
		t.Errorf("second move went to %q, want %q", res2.Path, want)
	}
}

func containsPath(paths []string, want string) bool {
	for _, p := range paths {
		if scan.NormPath(p) == scan.NormPath(want) {
			return true
		}
	}
	return false
}

// 按规矩拒绝：Steam 游戏、正在运行、已经在游戏位置里、没有安装目录、目录丢了、
// 安装目录里装着 SaveHub 自己的数据。
func TestMoveInstallRefusals(t *testing.T) {
	f := newFixture(t)
	root := f.svc.store.Root()

	// Steam 游戏不归这里管。
	steam := f.unityGameFolder("SteamGame", "Studio", "Steam Game")
	added, err := f.svc.AddGameFromFolder(steam, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.store.Update(func(l *store.Library) error {
		l.Games[0].SteamAppID = "480"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.MoveInstallToGamesDir(added.Game.ID); err == nil || !strings.Contains(err.Error(), "Steam") {
		t.Errorf("steam game: err = %v, want it refused", err)
	}

	// 正在运行的不搬。
	plain := f.unityGameFolder("BusyGame", "Studio", "Busy Game")
	busy, err := f.svc.AddGameFromFolder(plain, "", "")
	if err != nil {
		t.Fatal(err)
	}
	f.svc.loadProcs = func() (procTable, error) { return fakeProcs{"busygame.exe": true}, nil }
	if _, err := f.svc.MoveInstallToGamesDir(busy.Game.ID); !errors.Is(err, ErrGameRunning) {
		t.Errorf("running game: err = %v, want ErrGameRunning", err)
	}
	f.svc.loadProcs = func() (procTable, error) { return fakeProcs{}, nil }

	// 已经在游戏位置里的不搬。
	inCommon := filepath.Join(root, "common", "InCommon")
	f.write(filepath.Join(inCommon, "InCommon.exe"), "exe")
	inside, err := f.svc.AddGameFromFolder(inCommon, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.MoveInstallToGamesDir(inside.Game.ID); err == nil || !strings.Contains(err.Error(), "已经在游戏位置里") {
		t.Errorf("game inside the games dir: err = %v, want it refused", err)
	}

	// 没有安装目录的（只认了存档目录）不搬。
	bare, err := f.svc.AddGame(f.newSaveDir("Sample Quest", "v1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.MoveInstallToGamesDir(bare.ID); err == nil || !strings.Contains(err.Error(), "还没有安装目录") {
		t.Errorf("game without an install dir: err = %v, want it refused", err)
	}

	// 安装目录已经不在了的不搬。
	gone := f.unityGameFolder("GoneGame", "Studio", "Gone Game")
	goneAdded, err := f.svc.AddGameFromFolder(gone, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.MoveInstallToGamesDir(goneAdded.Game.ID); err == nil || !strings.Contains(err.Error(), "已经不在了") {
		t.Errorf("missing install dir: err = %v, want it refused", err)
	}

	// 安装目录里装着 SaveHub 自己的数据（比如就是存档库本身）不搬。
	homed, err := f.svc.store.AddGame(store.Game{Name: "Rooty", Path: filepath.Join(root, "s"), InstallDir: root})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.MoveInstallToGamesDir(homed.ID); err == nil || !strings.Contains(err.Error(), "互相包含") {
		t.Errorf("install dir holding the library: err = %v, want it refused", err)
	}
}

// 搬完之后，旧安装目录就算又被放回来（残留、误放回去），嗅探也不会从旧路径再建一条。
func TestMoveInstallKeepsTheOldPathIgnored(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "elsewhere", "BraveGame")
	f.write(filepath.Join(install, "BraveGame.exe"), "exe")
	f.write(filepath.Join(install, "save", "slot1.dat"), "v1")
	added, err := f.svc.AddGameFromFolder(install, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.MoveInstallToGamesDir(added.Game.ID); err != nil {
		t.Fatal(err)
	}
	// 旧路径上又出现了同样的东西（删没删干净的残留）。
	f.write(filepath.Join(install, "save", "slot1.dat"), "v1")
	if res, err := f.svc.Refresh(); err != nil || res.Added != 0 {
		t.Fatalf("refresh after the move = %+v, %v; want nothing new", res, err)
	}
	list, err := f.svc.ListGames()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range list {
		if strings.EqualFold(g.Name, "BraveGame") && !g.InGamesDir {
			t.Errorf("a game came back from the old path: %+v", g)
		}
	}
}
