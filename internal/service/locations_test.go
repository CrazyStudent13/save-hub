package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

// addLocation 给库添加一个存放位置 path。
func (f fixture) addLocation(path string) LocationView {
	f.t.Helper()
	info, err := f.svc.AddLocation(path)
	if err != nil {
		f.t.Fatalf("AddLocation(%s): %v", path, err)
	}
	for _, loc := range info.Locations {
		if loc.Path == filepath.Clean(path) {
			return loc
		}
	}
	f.t.Fatalf("location %s is not listed after adding: %+v", path, info.Locations)
	return LocationView{}
}

func locationByID(info StorageInfo, id string) LocationView {
	for _, loc := range info.Locations {
		if loc.ID == id {
			return loc
		}
	}
	return LocationView{}
}

func TestCheckLocationExplainsWhyItWillNotDo(t *testing.T) {
	f := newFixture(t)
	main := f.svc.store.Root()
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	f.addLocation(extra)
	save := f.newSaveDir("Sample Quest", "v1")
	f.add(save)

	cases := map[string]string{
		main:                            "这里就是现在存放的位置",
		filepath.Join(main, "nested"):   "它和现在存放的位置互相包含",
		filepath.Dir(main):              "它和现在存放的位置互相包含",
		extra:                           "它和添加过的存放位置",
		filepath.Join(extra, "in"):      "它和添加过的存放位置",
		save:                            "Sample Quest 的存档目录",
		filepath.Join(save, "sub"):      "它在 Sample Quest 的存档目录里面",
		f.roots.Documents:               "这是系统的文件夹",
		filepath.VolumeName(main) + `\`: "不能直接放在盘符根目录下",
		"relative/path":                 "请选择一个完整的路径",
		filepath.Join(f.home, "afile"):  "这个位置是一个文件，不是文件夹",
	}
	f.write(filepath.Join(f.home, "afile"), "x")
	for path, want := range cases {
		c, err := f.svc.CheckLocation(path)
		if err != nil {
			t.Errorf("CheckLocation(%s): %v", path, err)
			continue
		}
		if problems := strings.Join(c.Problems, "｜"); !strings.Contains(problems, want) {
			t.Errorf("CheckLocation(%s) problems = %q, want one containing %q", path, c.Problems, want)
		}
	}

	// 里面已经有一个存档库的文件夹，不能再当别的存放位置。
	clone := filepath.Join(f.home, "another-library")
	f.write(store.IndexPath(clone), "{}")
	if c, _ := f.svc.CheckLocation(clone); len(c.Problems) != 1 || !strings.Contains(c.Problems[0], "已经有一个存档库") {
		t.Errorf("CheckLocation(a library) problems = %q", c.Problems)
	}

	// 干净的空文件夹没问题，顺手报上剩余空间。
	c, err := f.svc.CheckLocation(filepath.Join(f.home, "fine"))
	if err != nil || len(c.Problems) != 0 || !c.Empty || c.Free < 0 {
		t.Errorf("CheckLocation(fine) = %+v, %v; want no problems, empty, and a free space figure", c, err)
	}
}

func TestAddLocationAndStoragePerLocation(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	f.backup(quest)
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	loc := f.addLocation(extra)

	info, err := f.svc.Storage()
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Locations) != 2 || !info.Locations[0].Main || info.Locations[0].ID != "" {
		t.Fatalf("locations = %+v, want the main one first", info.Locations)
	}
	if main := info.Locations[0]; main.Path != f.svc.store.Root() || !main.Default || main.Games != 1 || main.Count != 1 || main.Used <= 0 || main.Free < 0 {
		t.Errorf("main = %+v", main)
	}
	if other := locationByID(info, loc.ID); other.Path != extra || other.Default || other.Games != 0 || other.Count != 0 || other.Used != 0 || other.Free < 0 || other.Missing {
		t.Errorf("added location = %+v", other)
	}
	if info.Count != 1 || info.Used != info.Locations[0].Used || info.Root != f.svc.store.Root() {
		t.Errorf("totals = %+v", info)
	}
	// 添加时不在那儿建任何东西：第一次有备份放进去才建。
	if _, err := os.Stat(extra); !os.IsNotExist(err) {
		t.Errorf("adding a location must not create anything, stat err = %v", err)
	}

	// 重样的、和主位置重叠的，不收。
	if _, err := f.svc.AddLocation(extra); err == nil {
		t.Error("adding the same location twice must be refused")
	}
	if _, err := f.svc.AddLocation(f.svc.store.Root()); err == nil {
		t.Error("the main location is not a valid new location")
	}
	if got := len(f.svc.store.Library().Locations); got != 1 {
		t.Errorf("locations in the index = %d, want 1", got)
	}
}

func TestRemoveLocationRefusesWhileGamesAreThere(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	f.backup(quest)
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	loc := f.addLocation(extra)
	if _, err := f.svc.MoveGame(quest.ID, loc.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.RemoveLocation(loc.ID); err == nil || !strings.Contains(err.Error(), "1 款游戏") {
		t.Errorf("removing a location that still holds backups: err = %v, want a refusal naming the count", err)
	}

	// 挪回主位置就能移除了。只从名单里去掉，那儿的文件夹不删。
	if _, err := f.svc.MoveGame(quest.ID, ""); err != nil {
		t.Fatal(err)
	}
	info, err := f.svc.RemoveLocation(loc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Locations) != 1 {
		t.Errorf("locations after removal = %+v, want only the main one", info.Locations)
	}
	if _, err := os.Stat(filepath.Join(extra, "snapshots")); err != nil {
		t.Errorf("removing a location must not delete anything: %v", err)
	}
	if _, err := f.svc.RemoveLocation("nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("removing an unknown location: err = %v, want ErrNotFound", err)
	}
}

func TestSetDefaultLocation(t *testing.T) {
	f := newFixture(t)
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	loc := f.addLocation(extra)

	info, err := f.svc.SetDefaultLocation(loc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !locationByID(info, loc.ID).Default || info.Locations[0].Default {
		t.Errorf("default after setting = %+v", info.Locations)
	}
	if f.svc.store.Library().DefaultLocation != loc.ID {
		t.Error("the default must be recorded in the index")
	}
	if _, err := f.svc.SetDefaultLocation("nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("setting an unknown default: err = %v, want ErrNotFound", err)
	}
	// 移除默认位置后，默认回到主位置。
	if _, err := f.svc.RemoveLocation(loc.ID); err != nil {
		t.Fatal(err)
	}
	if info, _ := f.svc.Storage(); !info.Locations[0].Default || f.svc.store.Library().DefaultLocation != "" {
		t.Errorf("after removing the default location: %+v, default = %q", info.Locations, f.svc.store.Library().DefaultLocation)
	}
}

// 默认位置改了以后：新游戏的备份存到那儿，之前已经有备份的游戏原地不动；从那儿照常能恢复。
func TestSyncBackupIntoTheDefaultLocationAndRestore(t *testing.T) {
	f := newFixture(t)
	old := f.add(f.newSaveDir("Sample Racing", "v1"))
	f.backup(old)

	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	loc := f.addLocation(extra)
	if _, err := f.svc.SetDefaultLocation(loc.ID); err != nil {
		t.Fatal(err)
	}

	quest := f.add(f.newSaveDir("Knight", "v1"))
	back := f.backup(quest)
	got := f.get(quest.ID)
	if got.LocationID != loc.ID || got.LocationPath != extra || !got.LocationDefault {
		t.Errorf("new game location = id %q path %q default %v", got.LocationID, got.LocationPath, got.LocationDefault)
	}
	if want := filepath.Join(extra, "snapshots", "Knight"); got.BackupDir != want {
		t.Errorf("backup dir = %q, want %q", got.BackupDir, want)
	}
	for _, p := range []string{filepath.Join(got.BackupDir, back.SnapshotID), store.MetaPath(extra, store.Game{DataFolder: "Knight"}, back.SnapshotID)} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing in the extra location: %s: %v", p, err)
		}
	}
	if old := f.get(old.ID); old.LocationID != "" || old.LocationPath != f.svc.store.Root() || old.LocationDefault {
		t.Errorf("the older game must stay in the main location: %+v", old)
	}

	// 从那儿恢复；恢复前自动留的底也进了同一个位置。
	f.write(filepath.Join(quest.Path, "slot1.dat"), "changed")
	res, err := f.svc.Restore(quest.ID, back.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	if f.read(filepath.Join(quest.Path, "slot1.dat")) != "v1" {
		t.Error("restore from the extra location did not put the files back")
	}
	if kept := f.snapDir(res.KeptID); !strings.HasPrefix(kept, filepath.Join(extra, "snapshots")) {
		t.Errorf("the pre-restore copy went to %s", kept)
	}

	info, _ := f.svc.Storage()
	if main := info.Locations[0]; main.Games != 1 || main.Count != 1 {
		t.Errorf("main after = %+v", main)
	}
	if other := locationByID(info, loc.ID); other.Games != 1 || other.Count != 2 {
		t.Errorf("extra after = %+v, want one game with its backup and the pre-restore copy", other)
	}
}

// 把一款游戏的备份挪到别的位置：先复制、逐份核对，再改记录，最后才删旧文件；从新位置照常恢复。
func TestMoveGameCopiesVerifiesThenSwitches(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	first := f.backup(quest)
	f.write(filepath.Join(quest.Path, "slot1.dat"), "v2")
	second := f.backup(quest)
	racing := f.add(f.newSaveDir("Sample Racing", "v1"))
	f.backup(racing)
	main := f.svc.store.Root()
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	loc := f.addLocation(extra)

	res, err := f.svc.MoveGame(quest.ID, loc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Moved != 2 || res.Warning != "" {
		t.Errorf("move result = %+v, want two snapshots and no warning", res)
	}
	got := f.get(quest.ID)
	if got.LocationID != loc.ID || got.LocationPath != extra || got.LocationDefault {
		t.Errorf("location after the move: id %q path %q default %v", got.LocationID, got.LocationPath, got.LocationDefault)
	}
	if want := filepath.Join(extra, "snapshots", "Sample Quest"); got.BackupDir != want {
		t.Errorf("backup dir = %q, want %q", got.BackupDir, want)
	}
	for _, id := range []string{first.SnapshotID, second.SnapshotID} {
		if _, err := os.Stat(filepath.Join(got.BackupDir, id)); err != nil {
			t.Errorf("snapshot %s should be in the new location: %v", id, err)
		}
		if _, err := os.Stat(filepath.Join(main, "snapshots", "Sample Quest", id)); !os.IsNotExist(err) {
			t.Errorf("the old copy of %s should be gone, stat err = %v", id, err)
		}
	}
	if content := f.snapshotContent(second.SnapshotID); content["slot1.dat"] != "v2" {
		t.Errorf("moved snapshot holds %v", content)
	}
	if _, err := os.Stat(filepath.Join(main, "snapshots", "Sample Quest")); !os.IsNotExist(err) {
		t.Errorf("the empty folder in the old location should be tidied up, stat err = %v", err)
	}
	// 没挪的游戏原地不动。
	if racing := f.get(racing.ID); racing.LocationID != "" || racing.BackupDir != filepath.Join(main, "snapshots", "Sample Racing") {
		t.Errorf("the other game moved: %+v", racing)
	}

	// 从新位置恢复，之后的备份也进新位置。
	f.write(filepath.Join(quest.Path, "slot1.dat"), "v3")
	if _, err := f.svc.Restore(quest.ID, second.SnapshotID); err != nil {
		t.Fatal(err)
	}
	if f.read(filepath.Join(quest.Path, "slot1.dat")) != "v2" {
		t.Error("restore from the new location did not put the files back")
	}
	f.write(filepath.Join(quest.Path, "slot1.dat"), "v4")
	third := f.backup(quest)
	if dir := f.snapDir(third.SnapshotID); !strings.HasPrefix(dir, filepath.Join(extra, "snapshots")) {
		t.Errorf("the next backup went to %s, want the game's location", dir)
	}
	info, _ := f.svc.Storage()
	if other := locationByID(info, loc.ID); other.Games != 1 || other.Count != 4 {
		t.Errorf("extra location = %+v, want one game and four snapshots (two moved, one pre-restore, one new)", other)
	}

	// 原地不动的不让挪；挪回主位置照旧。
	if _, err := f.svc.MoveGame(quest.ID, loc.ID); err == nil {
		t.Error("moving to the same location must be refused")
	}
	if _, err := f.svc.MoveGame(quest.ID, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("moving to an unknown location: err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.MoveGame(quest.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := f.get(quest.ID); got.LocationID != "" || got.LocationPath != main || !got.LocationDefault {
		t.Errorf("after moving back: id %q path %q", got.LocationID, got.LocationPath)
	}
	if _, err := os.Stat(filepath.Join(extra, "snapshots", "Sample Quest")); !os.IsNotExist(err) {
		t.Errorf("nothing of the game should stay in the extra location, stat err = %v", err)
	}
	if content := f.snapshotContent(second.SnapshotID); content["slot1.dat"] != "v2" {
		t.Errorf("snapshot after moving back holds %v", content)
	}
}

// 复制到一半校验对不上：原位置的备份一个字节不动，新位置不留半搬的东西。
func TestMoveGameLeavesSourceIntactWhenACopyFails(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	f.backup(quest)
	f.write(filepath.Join(quest.Path, "slot1.dat"), "v2")
	second := f.backup(quest)
	main := f.svc.store.Root()

	// 把索引里第二份快照的校验值改坏：第一份复制得过去，第二份对不上。
	data, err := os.ReadFile(store.IndexPath(main))
	if err != nil {
		t.Fatal(err)
	}
	var lib store.Library
	if err := json.Unmarshal(data, &lib); err != nil {
		t.Fatal(err)
	}
	lib.Games[0].Snapshots[1].Hash = "tampered"
	data, _ = json.Marshal(&lib)
	f.write(store.IndexPath(main), string(data))
	reloaded, err := store.Open(main)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.store.Adopt(reloaded)

	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	loc := f.addLocation(extra)
	if _, err := f.svc.MoveGame(quest.ID, loc.ID); err == nil || !strings.Contains(err.Error(), "校验对不上") {
		t.Fatalf("MoveGame error = %v, want the verification to fail", err)
	}
	if content := f.snapshotContent(second.SnapshotID); content["slot1.dat"] != "v2" {
		t.Errorf("the source snapshot changed: %v", content)
	}
	if got := f.get(quest.ID); got.LocationID != "" || got.LocationPath != main {
		t.Errorf("the record must still point at the main location: %+v", got)
	}
	if entries, err := os.ReadDir(filepath.Join(extra, "snapshots")); err != nil || len(entries) != 0 {
		t.Errorf("files left in the new location = %v, %v; want none", entries, err)
	}
}

// 目标位置打不开（盘没插上之类）：动手之前就报出来，什么都不动。
func TestMoveGameNeedsTheTargetReachable(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	back := f.backup(quest)
	main := f.svc.store.Root()

	// 正常流程下检查会拦住；这里直接往名单里塞一个建不了文件夹的位置。
	blocked := filepath.Join(f.home, "not-a-folder")
	f.write(blocked, "x")
	bad, err := f.svc.store.AddLocation(blocked)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.MoveGame(quest.ID, bad.ID); err == nil || !strings.Contains(err.Error(), "打不开") {
		t.Errorf("MoveGame to an unreachable location: err = %v, want it refused as unreachable", err)
	}
	if got := f.get(quest.ID); got.LocationID != "" || got.LocationPath != main {
		t.Errorf("the game must stay where it was: %+v", got)
	}
	if content := f.snapshotContent(back.SnapshotID); content["slot1.dat"] != "v1" {
		t.Errorf("the snapshot changed: %v", content)
	}
}

// 还没有备份的游戏：只记下以后存到哪儿，不建任何东西；第一次备份进那个位置。
func TestMoveGameWithoutSnapshotsOnlyRecords(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	loc := f.addLocation(extra)

	res, err := f.svc.MoveGame(quest.ID, loc.ID)
	if err != nil || res.Moved != 0 {
		t.Fatalf("MoveGame without snapshots = %+v, %v", res, err)
	}
	got := f.get(quest.ID)
	if got.LocationID != loc.ID || got.LocationPath != extra || got.BackupDir != "" {
		t.Errorf("location = id %q path %q dir %q", got.LocationID, got.LocationPath, got.BackupDir)
	}
	if _, err := os.Stat(extra); !os.IsNotExist(err) {
		t.Errorf("nothing must be created before the first backup, stat err = %v", err)
	}
	back := f.backup(quest)
	if dir := f.snapDir(back.SnapshotID); dir != filepath.Join(extra, "snapshots", "Sample Quest", back.SnapshotID) {
		t.Errorf("first backup went to %s", dir)
	}
}

// 别的存放位置打不开（盘没插上）：统计里标出来，不报错；放在那儿的备份显示丢失，恢复被拒。
func TestStorageFlagsAMissingLocation(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	back := f.backup(quest)
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	loc := f.addLocation(extra)
	if _, err := f.svc.MoveGame(quest.ID, loc.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(extra); err != nil { // 盘没插上就是这个效果
		t.Fatal(err)
	}

	info, err := f.svc.Storage()
	if err != nil {
		t.Fatalf("Storage must not fail because a location is unreachable: %v", err)
	}
	if other := locationByID(info, loc.ID); !other.Missing || other.Count != 0 || other.Games != 1 {
		t.Errorf("missing location = %+v", other)
	}
	if info.Count != 0 {
		t.Errorf("total count = %d, want 0 while the location is away", info.Count)
	}
	for _, snap := range f.get(quest.ID).Snapshots {
		if !snap.Missing {
			t.Errorf("snapshot %s should be reported missing while its location is away", snap.ID)
		}
	}
	if _, err := f.svc.Restore(quest.ID, back.SnapshotID); err == nil {
		t.Error("restoring from an unreachable location must fail")
	}
}

// 整个库「更改位置」搬到新地方时，别的存放位置里的备份原地不动，名单照旧跟着索引走。
func TestChangeDataDirLeavesOtherLocationsAlone(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	f.backup(quest)
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	loc := f.addLocation(extra)
	if _, err := f.svc.MoveGame(quest.ID, loc.ID); err != nil {
		t.Fatal(err)
	}
	racing := f.add(f.newSaveDir("Sample Racing", "v1"))
	racingBack := f.backup(racing)

	target := filepath.Join(f.home, "moved", "SaveHub")
	if _, err := f.svc.ChangeDataDir(target, ModeMigrate); err != nil {
		t.Fatal(err)
	}
	if f.svc.store.Root() != target {
		t.Errorf("data dir = %q, want %q", f.svc.store.Root(), target)
	}
	if len(f.svc.store.Library().Locations) != 1 {
		t.Fatalf("locations after the move = %+v", f.svc.store.Library().Locations)
	}
	got := f.get(quest.ID)
	if got.LocationID != loc.ID || got.LocationPath != extra {
		t.Errorf("the game in the extra location: id %q path %q", got.LocationID, got.LocationPath)
	}
	if content := f.snapshotContent(got.Snapshots[0].ID); content["slot1.dat"] != "v1" {
		t.Errorf("snapshot in the extra location = %v, it must stay put", content)
	}
	if dir := f.snapDir(racingBack.SnapshotID); !strings.HasPrefix(dir, target) {
		t.Errorf("the main location's snapshot went to %s, want under %s", dir, target)
	}
}

// 存档目录不能和任何存放位置重叠：恢复时会整个替换这个目录，选到位置里面代价太大。
func TestSaveDirMustNotOverlapAnyLocation(t *testing.T) {
	f := newFixture(t)
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	f.addLocation(extra)
	save := filepath.Join(extra, "saves", "Knight")
	f.write(filepath.Join(save, "slot1.dat"), "v1")

	// 添加游戏时就拦下。
	if _, err := f.svc.AddGame(save); err == nil || !strings.Contains(err.Error(), "存放位置重叠") {
		t.Errorf("AddGame inside a location: err = %v, want it refused", err)
	}
	// 游戏先在库里、位置后来才加的：恢复时再查一遍。
	knight, err := f.svc.store.AddGame(store.Game{Name: "Knight", Path: save})
	if err != nil {
		t.Fatal(err)
	}
	back, err := f.svc.Backup(knight.ID, knight.Slots[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	if _, err := f.svc.Restore(knight.ID, back.SnapshotID); err == nil || !strings.Contains(err.Error(), "存放位置重叠") {
		t.Errorf("restore into a save dir inside a location: err = %v, want it refused", err)
	}
	if f.read(filepath.Join(save, "slot1.dat")) != "v2" {
		t.Error("the save dir must be untouched by a refused restore")
	}
	// 更改主位置时也不能挑一个和添加过的位置重叠的地方。
	if c, _ := f.svc.CheckDataDir(filepath.Join(extra, "inner")); len(c.Problems) == 0 {
		t.Errorf("CheckDataDir inside an added location = %+v, want problems", c)
	}
}
