package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 「存档位置」：把所有游戏的备份集中到一个文件夹里，和基础数据、游戏位置各管各的目录。

// locationIDAt 在位置名单里找 path 对应的 ID；没有时 ok 为 false。
func locationIDAt(lib store.Library, path string) (string, bool) {
	for _, loc := range lib.Locations {
		if loc.Path == filepath.Clean(path) {
			return loc.ID, true
		}
	}
	return "", false
}

// tamperSnapshotHash 把库里某款游戏第一份快照的校验值改成 tampered，重新打开存储。
// 用来模拟「复制过去之后校验对不上」。
func (f fixture) tamperSnapshotHash(gameID string) {
	f.t.Helper()
	main := f.svc.store.Root()
	data, err := os.ReadFile(store.IndexPath(main))
	if err != nil {
		f.t.Fatal(err)
	}
	var lib store.Library
	if err := json.Unmarshal(data, &lib); err != nil {
		f.t.Fatal(err)
	}
	for i := range lib.Games {
		if lib.Games[i].ID == gameID {
			lib.Games[i].Snapshots[0].Hash = "tampered"
		}
	}
	data, _ = json.Marshal(&lib)
	f.write(store.IndexPath(main), string(data))
	reloaded, err := store.Open(main)
	if err != nil {
		f.t.Fatal(err)
	}
	f.svc.store.Adopt(reloaded)
}

// 选「存档位置」的规则：基础数据自己的文件夹和已添加的存放位置都可以选；
// 备份已经集中在这儿时提示不用改；和存档目录互相包含的照旧拒绝。
func TestCheckSavesDirRules(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	f.backup(quest)
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	f.addLocation(extra)
	racing := f.add(f.newSaveDir("Sample Racing", "v1"))
	f.backup(racing)
	if _, err := f.svc.MoveGame(racing.ID, mustLocationID(t, f, extra)); err != nil {
		t.Fatal(err)
	}

	// 基础数据自己可以选：还有备份散在别处，选它就是把它们集中过来。
	if c, err := f.svc.CheckSavesDir(f.svc.store.Root()); err != nil || len(c.Problems) != 0 {
		t.Errorf("CheckSavesDir(the data dir) = %+v, %v; want it allowed", c, err)
	}
	// 已添加的位置也可以选。
	if c, err := f.svc.CheckSavesDir(extra); err != nil || len(c.Problems) != 0 {
		t.Errorf("CheckSavesDir(an added location) = %+v, %v; want it allowed", c, err)
	}
	// 位置里面的子文件夹不行。
	if c, err := f.svc.CheckSavesDir(filepath.Join(extra, "inner")); err != nil || len(c.Problems) == 0 {
		t.Errorf("CheckSavesDir(inside a location) = %+v, %v; want problems", c, err)
	}
	// 和存档目录互相包含的照旧拒绝。
	if c, err := f.svc.CheckSavesDir(quest.Path); err != nil || !strings.Contains(strings.Join(c.Problems, "｜"), "Sample Quest") {
		t.Errorf("CheckSavesDir(a save dir) = %+v, %v; want it refused", c, err)
	}

	// 集中到一个新文件夹之后再来一遍：再选同一个地方要说「就是现在的存档位置」。
	target := filepath.Join(f.home, "consolidated")
	if _, err := f.svc.ChangeSavesDir(target); err != nil {
		t.Fatal(err)
	}
	c, err := f.svc.CheckSavesDir(target)
	if err != nil || len(c.Problems) != 1 || !strings.Contains(c.Problems[0], "这里就是现在的存档位置") {
		t.Errorf("CheckSavesDir(the current saves dir) = %+v, %v; want the no-op hint", c, err)
	}
}

// mustLocationID 返回 path 在位置名单里的 ID，没有就失败。
func mustLocationID(t *testing.T, f fixture, path string) string {
	t.Helper()
	id, ok := locationIDAt(f.svc.store.Library(), path)
	if !ok {
		t.Fatalf("location %s is not listed", path)
	}
	return id
}

// 集中搬：每个位置里的游戏都搬到新文件夹，文件齐全、记录跟着走，搬空的位置从名单里去掉，
// 空掉的 snapshots 文件夹收走；还没有备份的游戏记过去；之后的新备份照常进新位置。
func TestChangeSavesDirConsolidatesEveryLocation(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	questBack := f.backup(quest)
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	f.addLocation(extra)
	racing := f.add(f.newSaveDir("Sample Racing", "v1"))
	racingBack := f.backup(racing)
	if _, err := f.svc.MoveGame(racing.ID, mustLocationID(t, f, extra)); err != nil {
		t.Fatal(err)
	}
	lancer := f.add(f.newSaveDir("Sample Lancer", "v1"))

	target := filepath.Join(f.home, "consolidated")
	res, err := f.svc.ChangeSavesDir(target)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Moved || res.Warning != "" {
		t.Errorf("result = %+v, want moved without warnings", res)
	}

	// 名单里只剩主位置和新位置，新位置是默认，两份备份都在。
	info := res.Storage
	if len(info.Locations) != 2 || !info.Locations[0].Main {
		t.Fatalf("locations after = %+v, want the main one first", info.Locations)
	}
	saves := info.Locations[1]
	if saves.Path != target || !saves.Default || saves.Games != 2 || saves.Count != 2 {
		t.Errorf("the new location = %+v, want two games with two backups", saves)
	}
	if f.svc.store.Library().DefaultLocation != saves.ID {
		t.Errorf("default = %q, want the new location", f.svc.store.Library().DefaultLocation)
	}
	if _, ok := locationIDAt(f.svc.store.Library(), extra); ok {
		t.Errorf("the emptied location is still listed: %+v", f.svc.store.Library().Locations)
	}
	// 搬空的位置收掉了 snapshots 文件夹；基础数据自己的 snapshots 不动。
	if _, err := os.Stat(filepath.Join(extra, "snapshots")); !os.IsNotExist(err) {
		t.Errorf("the emptied location's snapshots folder should be gone, stat err = %v", err)
	}

	// 两份备份都齐全，内容对，记录都指向新位置；还没有备份的游戏也记了过去。
	for _, tc := range []struct{ id, snap, game string }{
		{quest.ID, questBack.SnapshotID, "Sample Quest"},
		{racing.ID, racingBack.SnapshotID, "Sample Racing"},
	} {
		got := f.get(tc.id)
		if got.LocationPath != target || got.BackupDir != filepath.Join(target, "snapshots", tc.game) {
			t.Errorf("%s: location %q dir %q, want under %s", tc.game, got.LocationPath, got.BackupDir, target)
		}
		if content := f.snapshotContent(tc.snap); content["slot1.dat"] != "v1" {
			t.Errorf("%s: moved snapshot holds %v", tc.game, content)
		}
	}
	if lancer := f.get(lancer.ID); lancer.LocationID != saves.ID || lancer.BackupDir != "" {
		t.Errorf("the game without backups: id %q dir %q", lancer.LocationID, lancer.BackupDir)
	}

	// 之后的新备份照常进新位置。
	f.write(filepath.Join(quest.Path, "slot1.dat"), "v2")
	second := f.backup(quest)
	if dir := f.snapDir(second.SnapshotID); !strings.HasPrefix(dir, filepath.Join(target, "snapshots")) {
		t.Errorf("the next backup went to %s, want under %s", dir, target)
	}
}

// 目标就是基础数据自己：散在外面的备份集中回来，位置名单清空，默认回到主位置。
func TestChangeSavesDirBackIntoTheDataDir(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	back := f.backup(quest)
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	extraID := mustLocationID(t, f, f.addLocation(extra).Path)
	if _, err := f.svc.MoveGame(quest.ID, extraID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetDefaultLocation(extraID); err != nil {
		t.Fatal(err)
	}

	res, err := f.svc.ChangeSavesDir(f.svc.store.Root())
	if err != nil || !res.Moved {
		t.Fatalf("ChangeSavesDir(the data dir) = %+v, %v", res, err)
	}
	info, _ := f.svc.Storage()
	if len(info.Locations) != 1 || !info.Locations[0].Default {
		t.Errorf("locations after = %+v, want only the main one as default", info.Locations)
	}
	if f.svc.store.Library().DefaultLocation != "" {
		t.Errorf("default = %q, want the main location", f.svc.store.Library().DefaultLocation)
	}
	got := f.get(quest.ID)
	if got.LocationID != "" || got.LocationPath != f.svc.store.Root() {
		t.Errorf("the game: id %q path %q", got.LocationID, got.LocationPath)
	}
	if content := f.snapshotContent(back.SnapshotID); content["slot1.dat"] != "v1" {
		t.Errorf("the snapshot moved back holds %v", content)
	}
	if _, err := os.Stat(filepath.Join(extra, "snapshots")); !os.IsNotExist(err) {
		t.Errorf("the emptied location's snapshots folder should be gone, stat err = %v", err)
	}
}

// 中途失败：已搬的照常可用，没搬的留在原地，报出搬了几款；把原因修好再试一次接着搬完。
func TestChangeSavesDirStopsAndRetriesWhenACopyFails(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	f.backup(quest)
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	f.addLocation(extra)
	racing := f.add(f.newSaveDir("Sample Racing", "v1"))
	f.backup(racing)
	if _, err := f.svc.MoveGame(racing.ID, mustLocationID(t, f, extra)); err != nil {
		t.Fatal(err)
	}
	// 把 racing 的校验值改坏：quest 搬得过去，racing 复制过去之后对不上。
	f.tamperSnapshotHash(racing.ID)

	target := filepath.Join(f.home, "consolidated")
	if _, err := f.svc.ChangeSavesDir(target); err == nil || !strings.Contains(err.Error(), "已经搬了 1 款") {
		t.Fatalf("ChangeSavesDir error = %v, want it to stop after one game", err)
	}
	if got := f.get(quest.ID); got.LocationPath != target {
		t.Errorf("quest after the stop: %+v, want it at the new folder", got)
	}
	if content := f.snapshotContent(f.get(quest.ID).Snapshots[0].ID); content["slot1.dat"] != "v1" {
		t.Errorf("the moved snapshot holds %v", content)
	}
	if got := f.get(racing.ID); got.LocationPath != extra {
		t.Errorf("racing after the stop: %+v, want it untouched in the old location", got)
	}

	// 把校验值修回真实值（重新算一遍这份备份的哈希），再试一次：接着搬完。
	f.fixSnapshotHash(racing.ID)
	if _, err := f.svc.ChangeSavesDir(target); err != nil {
		t.Fatalf("the retry failed: %v", err)
	}
	if got := f.get(racing.ID); got.LocationPath != target {
		t.Errorf("racing after the retry: %+v, want it consolidated", got)
	}
	if _, ok := locationIDAt(f.svc.store.Library(), extra); ok {
		t.Errorf("the emptied location is still listed after the retry: %+v", f.svc.store.Library().Locations)
	}
	if content := f.snapshotContent(f.get(racing.ID).Snapshots[0].ID); content["slot1.dat"] != "v1" {
		t.Errorf("racing's snapshot after the retry holds %v", content)
	}
}

// fixSnapshotHash 把库里某款游戏第一份快照的校验值修回磁盘内容的真实哈希。
func (f fixture) fixSnapshotHash(gameID string) {
	f.t.Helper()
	main := f.svc.store.Root()
	data, err := os.ReadFile(store.IndexPath(main))
	if err != nil {
		f.t.Fatal(err)
	}
	var lib store.Library
	if err := json.Unmarshal(data, &lib); err != nil {
		f.t.Fatal(err)
	}
	stats, err := archive.InspectDir(f.snapDir(f.get(gameID).Snapshots[0].ID))
	if err != nil {
		f.t.Fatal(err)
	}
	for i := range lib.Games {
		if lib.Games[i].ID == gameID {
			lib.Games[i].Snapshots[0].Hash = stats.Hash
		}
	}
	data, _ = json.Marshal(&lib)
	f.write(store.IndexPath(main), string(data))
	reloaded, err := store.Open(main)
	if err != nil {
		f.t.Fatal(err)
	}
	f.svc.store.Adopt(reloaded)
}
