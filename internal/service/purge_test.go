package service

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/trash"
)

// flakyBin 是测试里的回收站：failPath 以外的目录照常回收，碰到 failPath 就报错。
type flakyBin struct {
	failPath string
	dirs     []string // 已经放进回收站的目录，按先后
}

func (b *flakyBin) Available(string) error { return nil }

func (b *flakyBin) Recycle(path string) error {
	if path == b.failPath {
		return errors.New("回收站满了")
	}
	b.dirs = append(b.dirs, path)
	return os.RemoveAll(path)
}

// 中途回收失败时，错误里要说明这次哪些目录已经进了回收站，免得用户不知道去哪找回。
func TestPurgeGameReportsAlreadyRecycledOnMidwayFailure(t *testing.T) {
	f := newFixture(t)
	first := filepath.Join(f.home, "saves", "First")
	second := filepath.Join(f.home, "saves", "Second")
	f.write(filepath.Join(first, "slot1.dat"), "a")
	f.write(filepath.Join(second, "slot1.dat"), "b")
	g := f.addMulti("TwoDirs", first, second)
	bin := &flakyBin{failPath: second}
	f.svc.recycleBin = bin

	res, err := f.svc.PurgeGame(g.ID)
	if err == nil {
		t.Fatal("PurgeGame should fail when the second dir cannot be recycled")
	}
	if !strings.Contains(err.Error(), first) {
		t.Errorf("error %q should mention the dir already sent to the recycle bin: %s", err, first)
	}
	if !slices.Equal(res.DeletedDirs, []string{first}) {
		t.Errorf("DeletedDirs = %v, want [%s]", res.DeletedDirs, first)
	}
	if !slices.Equal(bin.dirs, []string{first}) {
		t.Errorf("recycled = %v, want [%s]", bin.dirs, first)
	}
	// 没放进去的目录原样留着，游戏记录也留着，方便用户处理后再试。
	if _, err := os.Stat(second); err != nil {
		t.Errorf("the dir that failed should be untouched: %v", err)
	}
	if got := f.get(g.ID); got.ID != g.ID {
		t.Errorf("the game record should survive: %+v", got)
	}
}

func TestPurgeGameClearsLocalDirsSnapshotsAndArtifacts(t *testing.T) {
	f := newFixture(t)
	g := f.newUnityGame("Pikmin", "v1")
	backup := f.backup(g)
	owner := f.owner(backup.SnapshotID) // 游戏清掉之后就查不到它的文件夹了，先记下
	saveDir := g.Path
	vendorDir := filepath.Dir(saveDir)
	iconPath := filepath.Join(f.svc.store.IconsDir(), g.ID+".png")
	aiDir := filepath.Join(f.svc.store.Root(), "ai", g.ID)
	f.write(iconPath, "icon")
	f.write(filepath.Join(aiDir, backup.SnapshotID+".json"), "{}")

	res, err := f.svc.PurgeGame(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.DeletedDirs, []string{saveDir}) {
		t.Errorf("DeletedDirs = %v, want [%s]", res.DeletedDirs, saveDir)
	}
	if res.RemovedSnapshots != 1 {
		t.Errorf("RemovedSnapshots = %d, want 1", res.RemovedSnapshots)
	}
	if !slices.Contains(res.CleanedParents, vendorDir) {
		t.Errorf("CleanedParents = %v, want it to contain %s", res.CleanedParents, vendorDir)
	}
	for _, p := range []string{saveDir, vendorDir, f.svc.store.SnapshotDir(owner, backup.SnapshotID), iconPath, aiDir} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s should be deleted, stat err = %v", p, err)
		}
	}
	if _, err := os.Stat(f.roots.LocalLow); err != nil {
		t.Errorf("the LocalLow root should stay: %v", err)
	}
	if games, _ := f.svc.ListGames(); len(games) != 0 {
		t.Errorf("the game should be removed from the library: %+v", games)
	}
	again, err := f.svc.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	if again.Added != 0 {
		t.Errorf("the purged game came back on refresh: added %d", again.Added)
	}
}

func TestPurgeGameRefusesWhileRunning(t *testing.T) {
	f := newFixture(t)
	g := f.newUnityGame("Pikmin", "v1")
	backup := f.backup(g)
	if err := f.svc.SetExeNames(g.ID, "pikmin.exe"); err != nil {
		t.Fatal(err)
	}
	f.svc.loadProcs = func() (procTable, error) { return fakeProcs{"pikmin.exe": true}, nil }

	if _, err := f.svc.PurgeGame(g.ID); !errors.Is(err, ErrGameRunning) {
		t.Fatalf("PurgeGame while running = %v, want ErrGameRunning", err)
	}
	if _, err := os.Stat(filepath.Join(g.Path, "slot1.dat")); err != nil {
		t.Errorf("local save should survive a refused purge: %v", err)
	}
	if _, err := os.Stat(f.snapDir(backup.SnapshotID)); err != nil {
		t.Errorf("snapshot should survive a refused purge: %v", err)
	}
	if got := f.get(g.ID); len(got.Snapshots) != 1 {
		t.Errorf("game record should survive a refused purge: %+v", got)
	}
}

func TestPurgeGameRefusesOverlappingOtherGameSaveDir(t *testing.T) {
	f := newFixture(t)
	parent := filepath.Join(f.home, "saves", "Shared")
	f.write(filepath.Join(parent, "GameA", "slot1.dat"), "a")
	f.add(parent)
	a := f.add(filepath.Join(parent, "GameA"))

	if _, err := f.svc.PurgeGame(a.ID); err == nil || !strings.Contains(err.Error(), "重叠") {
		t.Fatalf("PurgeGame with overlapping save dirs = %v, want an overlap error", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "GameA", "slot1.dat")); err != nil {
		t.Errorf("the nested save dir should survive: %v", err)
	}
	if got := f.get(a.ID); got.Name != "GameA" {
		t.Errorf("game record should survive a refused purge: %+v", got)
	}
}

func TestPurgeGameRefusesInstallDir(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Game", "v1")
	g := f.add(save)
	if err := f.svc.SetInstallDir(g.ID, save); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PurgeGame(g.ID); err == nil || !strings.Contains(err.Error(), "安装目录") {
		t.Fatalf("PurgeGame on the install dir = %v, want an install dir refusal", err)
	}
	if _, err := os.Stat(filepath.Join(save, "slot1.dat")); err != nil {
		t.Errorf("save should survive when the target is the install dir: %v", err)
	}
}

func TestPurgeGameKeepsInstallDirHoldingSaveDir(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "Games", "Foo")
	save := filepath.Join(install, "Saves")
	f.write(filepath.Join(save, "slot1.dat"), "a")
	g := f.add(save)
	if err := f.svc.SetInstallDir(g.ID, install); err != nil {
		t.Fatal(err)
	}

	res, err := f.svc.PurgeGame(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.DeletedDirs, []string{save}) {
		t.Errorf("DeletedDirs = %v, want [%s]", res.DeletedDirs, save)
	}
	if slices.Contains(res.CleanedParents, install) {
		t.Errorf("the install dir was cleaned as an empty parent: %v", res.CleanedParents)
	}
	if _, err := os.Stat(install); err != nil {
		t.Errorf("the install dir should stay: %v", err)
	}
	if _, err := os.Stat(save); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the save dir should be deleted, stat err = %v", err)
	}
}

// 本地存档目录进的是回收站，不是直接删；SaveHub 自己的备份照旧直接删。
func TestPurgeGameRecyclesLocalDirs(t *testing.T) {
	f := newFixture(t)
	g := f.newUnityGame("Pikmin", "v1")
	backup := f.backup(g)
	owner := f.owner(backup.SnapshotID) // 游戏清掉之后就查不到它的文件夹了，先记下
	if _, err := f.svc.PurgeGame(g.ID); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.bin.dirs, []string{g.Path}) {
		t.Errorf("recycled = %v, want [%s]", f.bin.dirs, g.Path)
	}
	if _, err := os.Stat(f.svc.store.SnapshotDir(owner, backup.SnapshotID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("SaveHub's own snapshot should be deleted outright: %v", err)
	}
}

// 存档目录所在的盘没有回收站（网络盘、部分 U 盘）：为了安全什么都不删，告诉用户去手动删。
func TestPurgeGameRefusesWithoutRecycleBin(t *testing.T) {
	f := newFixture(t)
	g := f.newUnityGame("Pikmin", "v1")
	backup := f.backup(g)
	f.bin.unavailable = true

	if _, err := f.svc.PurgeGame(g.ID); !errors.Is(err, trash.ErrUnavailable) {
		t.Fatalf("PurgeGame without a recycle bin = %v, want ErrUnavailable", err)
	}
	if len(f.bin.dirs) != 0 {
		t.Errorf("nothing should be recycled: %v", f.bin.dirs)
	}
	if _, err := os.Stat(g.Path); err != nil {
		t.Errorf("the save dir should be untouched: %v", err)
	}
	if _, err := os.Stat(f.snapDir(backup.SnapshotID)); err != nil {
		t.Errorf("the snapshot should be untouched too: %v", err)
	}
	if got := f.get(g.ID); got.ID != g.ID {
		t.Errorf("the game record should survive: %+v", got)
	}

	// 盘又有回收站了：照常清理。
	f.bin.unavailable = false
	if _, err := f.svc.PurgeGame(g.ID); err != nil {
		t.Fatalf("PurgeGame after the bin is back: %v", err)
	}
	if !slices.Equal(f.bin.dirs, []string{g.Path}) {
		t.Errorf("recycled = %v, want [%s]", f.bin.dirs, g.Path)
	}
}
