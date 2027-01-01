package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 启动时的清扫只删三类东西：临时文件夹、不属于任何备份的 AI 解读缓存、不在库里的游戏的图标。
// 备份本身哪怕索引里没记录也不碰，不认识的名字也不碰。
func TestCleanLeftoversRemovesOnlyTempFilesAndStaleCaches(t *testing.T) {
	f := newFixture(t)
	g := f.newUnityGame("Pikmin", "v1")
	current := f.backup(g)
	root := f.svc.store.Root()
	aiDir := filepath.Join(root, "ai", g.ID)

	// 该留的：现有备份和它的元数据、它的 AI 解读缓存、游戏的图标。
	f.write(filepath.Join(aiDir, current.SnapshotID+".json"), "{}")
	f.write(filepath.Join(f.svc.store.IconsDir(), g.ID+".png"), "icon")
	// 该删的：复制到一半的临时文件夹、不属于任何备份的缓存（含写到一半的 .tmp）、
	// 不在库里的游戏的缓存文件夹和图标。
	f.write(filepath.Join(f.svc.store.SnapshotsDir(), "tmp-abc", "part.dat"), "x")
	f.write(filepath.Join(aiDir, "dead0000dead0000.json"), "{}")
	f.write(filepath.Join(aiDir, "dead0000dead0001.json.tmp"), "{}")
	f.write(filepath.Join(root, "ai", "0123456789abcdef", "x.json"), "{}")
	f.write(filepath.Join(f.svc.store.IconsDir(), "0123456789abcdef.png"), "icon")
	// 不该碰的：索引里没有记录的备份文件夹（索引出过岔子时它可能就是仅剩的一份），
	// 以及不按游戏 ID 命名的东西。
	f.write(filepath.Join(f.svc.store.SnapshotDir(store.Game{}, "ffffffffffffffff"), "save.dat"), "save")
	f.write(filepath.Join(aiDir, "notes.txt"), "n")
	f.write(filepath.Join(f.svc.store.IconsDir(), "desktop.ini"), "x")

	f.svc.CleanLeftovers()

	want := []string{
		"ai/" + g.ID + "/" + current.SnapshotID + ".json",
		"ai/" + g.ID + "/notes.txt",
		"icons/" + g.ID + ".png",
		"icons/desktop.ini",
		"library.json",
		"snapshots/Pikmin/" + current.SnapshotID + ".json",
		"snapshots/Pikmin/" + current.SnapshotID + "/Player.log",
		"snapshots/Pikmin/" + current.SnapshotID + "/slot1.dat",
		"snapshots/ffffffffffffffff/save.dat",
	}
	slices.Sort(want)
	if got := tree(t, root); !slices.Equal(got, want) {
		t.Errorf("after cleanup the data dir holds:\n got %v\nwant %v", got, want)
	}

	// 存储打不开时什么都不做，也不崩。
	f.svc.store.Adopt(store.Broken(errors.New("disk on fire")))
	f.svc.CleanLeftovers()
}

// 有备份、恢复或换位置在进行时，启动清扫先跳过不删残留，等下次启动再收拾。
func TestCleanLeftoversSkipsWhileOperationRunning(t *testing.T) {
	f := newFixture(t)
	leftover := filepath.Join(f.svc.store.SnapshotsDir(), "tmp-busy", "part.dat")
	f.write(leftover, "x")

	if err := f.svc.beginOp(); err != nil {
		t.Fatal(err)
	}
	f.svc.CleanLeftovers()
	if _, err := os.Stat(leftover); err != nil {
		t.Errorf("CleanLeftovers must not touch leftovers while an operation is running: %v", err)
	}
	f.svc.endOp()

	if err := f.svc.beginChange(); err != nil {
		t.Fatal(err)
	}
	f.svc.CleanLeftovers()
	if _, err := os.Stat(leftover); err != nil {
		t.Errorf("CleanLeftovers must not touch leftovers while changing storage: %v", err)
	}
	f.svc.endChange()

	// 没有操作在进行时照常收拾。
	f.svc.CleanLeftovers()
	if _, err := os.Stat(leftover); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("CleanLeftovers should remove the leftover once nothing is running, stat err = %v", err)
	}
}

// 备份没了，它的 AI 解读缓存跟着没：删快照、清空留底、从列表移除游戏，以及留底轮换淘汰。
func TestRemovedSnapshotsTakeTheirAICacheWithThem(t *testing.T) {
	f := newFixture(t)
	g := f.newUnityGame("Pikmin", "v1")
	// 三份备份：前两份已经被顶进留底，最后一份是当前备份。
	var ids []string
	for i, content := range []string{"v1", "v2", "v3"} {
		if i > 0 {
			f.write(filepath.Join(g.Path, "slot1.dat"), content)
		}
		ids = append(ids, f.backup(g).SnapshotID)
	}
	for _, id := range ids {
		if err := f.svc.saveAICache(g.ID, id, map[string]AIProgress{"slot1": {Title: "t"}}); err != nil {
			t.Fatal(err)
		}
	}
	aiDir := filepath.Join(f.svc.store.Root(), "ai", g.ID)
	cache := func(want ...string) {
		t.Helper()
		files := make([]string, 0, len(want))
		for _, id := range want {
			files = append(files, id+".json")
		}
		slices.Sort(files)
		if got := tree(t, aiDir); !slices.Equal(got, files) {
			t.Errorf("AI cache = %v, want %v", got, files)
		}
	}

	// 删一份留底：只有它的缓存跟着没。
	if err := f.svc.DeleteSnapshot(g.ID, ids[0]); err != nil {
		t.Fatal(err)
	}
	cache(ids[1], ids[2])

	// 清空留底：当前备份的缓存留着。
	if err := f.svc.ClearKept(g.ID); err != nil {
		t.Fatal(err)
	}
	cache(ids[2])

	// 从列表移除：缓存文件夹和图标一起走。
	iconPath := filepath.Join(f.svc.store.IconsDir(), g.ID+".png")
	f.write(iconPath, "icon")
	if err := f.svc.RemoveGame(g.ID, true); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{aiDir, iconPath} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s should be deleted, stat err = %v", p, err)
		}
	}
}

// 留底满了会淘汰最旧的，被淘汰那几份的 AI 解读缓存也要跟着走。
func TestRotatedOutKeptLoseTheirAICache(t *testing.T) {
	f := newFixture(t)
	g := f.newUnityGame("Pikmin", "v1")
	oldest := f.backup(g).SnapshotID
	if err := f.svc.saveAICache(g.ID, oldest, map[string]AIProgress{"slot1": {Title: "t"}}); err != nil {
		t.Fatal(err)
	}

	// 再备份 KeptLimit + 1 份，留底超出上限，最早那份被淘汰。
	var last BackupResult
	for i := range store.KeptLimit + 1 {
		f.write(filepath.Join(g.Path, "slot1.dat"), fmt.Sprintf("v%d", i+2))
		last = f.backup(g)
	}
	if got := len(f.get(g.ID).Snapshots); got != store.KeptLimit+1 {
		t.Fatalf("snapshots = %d, want %d kept + 1 current", got, store.KeptLimit)
	}
	if _, err := os.Stat(f.svc.store.SnapshotDir(f.owner(last.SnapshotID), oldest)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the oldest snapshot should have been rotated out, stat err = %v", err)
	}
	if _, err := os.Stat(f.svc.aiCachePath(g.ID, oldest)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the rotated-out snapshot's AI cache should be gone too, stat err = %v", err)
	}
}
