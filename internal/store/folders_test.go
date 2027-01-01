package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// v5Game 描述旧版（索引版本 5）库里的一款游戏：快照平铺在 snapshots/<id>/。
// snaps 里留空的 ID 表示这份备份的文件夹早就丢了。
type v5Game struct {
	id, name string
	snaps    []string
}

// writeV5Library 造一个索引版本 5 的库，最后一份快照是当前备份，其余是留底。
func writeV5Library(t *testing.T, root string, games []v5Game) {
	t.Helper()
	lib := Library{Version: 5, Categories: []string{}, Ignored: []string{}}
	for _, vg := range games {
		slot := Slot{ID: "s-" + vg.id, Name: SlotName(1)}
		game := Game{
			ID: vg.id, Name: vg.name, Path: filepath.Join("games", vg.id), Source: SourceManual,
			ExeNames: []string{}, Categories: []string{}, LocalizedNames: map[string]string{},
			Slots: []Slot{slot},
		}
		for i, id := range vg.snaps {
			snap := Snapshot{ID: id, GameID: vg.id, Origin: OriginPreRestore, Hash: "h-" + id,
				CreatedAt: time.Date(2026, 12, 1, 0, i, 0, 0, time.Local)}
			if i == len(vg.snaps)-1 {
				snap.SlotID, snap.Origin = slot.ID, OriginBackup
			}
			if id != "" {
				dir := flatSnapshotPath(root, id)
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "save.dat"), []byte(vg.name+" "+id), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := writeJSON(flatSnapshotPath(root, id)+".json", newSidecar(&game, slot, snap.SlotID != "", snap)); err != nil {
					t.Fatal(err)
				}
			}
			game.Snapshots = append(game.Snapshots, snap)
		}
		lib.Games = append(lib.Games, game)
	}
	if err := writeJSON(IndexPath(root), lib); err != nil {
		t.Fatal(err)
	}
}

func mustGame(t *testing.T, s *Store, id string) Game {
	t.Helper()
	g, ok := s.Library().Find(id)
	if !ok {
		t.Fatalf("game %s is not in the library", id)
	}
	return g
}

func readSave(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "save.dat"))
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	return string(data)
}

// 索引版本 5 的库：快照平铺在 snapshots 下。打开时归进各自游戏的文件夹，文件夹名就是游戏名。
func TestOpenMovesFlatSnapshotsIntoGameFolders(t *testing.T) {
	root := t.TempDir()
	writeV5Library(t, root, []v5Game{
		{id: "g1", name: "Sample Quest", snaps: []string{"a000000000000001", "a000000000000002"}},
		{id: "g2", name: "Sample Racing", snaps: []string{"b000000000000001"}},
		{id: "g3", name: "Nothing Yet"},
	})

	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if s.Library().Version != 6 {
		t.Errorf("version = %d, want 6", s.Library().Version)
	}
	folders := map[string]string{}
	for _, id := range []string{"g1", "g2", "g3"} {
		folders[id] = mustGame(t, s, id).DataFolder
	}
	want := map[string]string{"g1": "Sample Quest", "g2": "Sample Racing", "g3": ""}
	for id, w := range want {
		if folders[id] != w {
			t.Errorf("game %s folder = %q, want %q", id, folders[id], w)
		}
	}
	g1 := mustGame(t, s, "g1")
	snap := g1.Snapshots[0]
	dir := s.SnapshotDir(g1, snap.ID)
	if filepath.Base(filepath.Dir(dir)) != "Sample Quest" {
		t.Errorf("snapshot %s resolved to %s, want it inside the game folder", snap.ID, dir)
	}
	if got := readSave(t, dir); got != "Sample Quest "+snap.ID {
		t.Errorf("snapshot %s holds %q", snap.ID, got)
	}
	if _, err := os.Stat(MetaPath(root, g1, snap.ID)); err != nil {
		t.Errorf("sidecar should have moved next to the snapshot: %v", err)
	}
	if _, err := os.Stat(flatSnapshotPath(root, snap.ID)); !os.IsNotExist(err) {
		t.Errorf("the flat folder should be gone, stat err = %v", err)
	}
	if _, err := os.Stat(flatSnapshotPath(root, snap.ID) + ".json"); !os.IsNotExist(err) {
		t.Errorf("the flat sidecar should be gone, stat err = %v", err)
	}
	// 第二份快照也进去了。
	if dir := s.SnapshotDir(g1, "a000000000000002"); filepath.Base(filepath.Dir(dir)) != "Sample Quest" {
		t.Errorf("second snapshot resolved to %s", dir)
	}

	// 再打开一次什么都不用做，文件照旧。
	again, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if dir := again.SnapshotDir(mustGame(t, again, "g1"), "a000000000000001"); readSave(t, dir) != "Sample Quest a000000000000001" {
		t.Errorf("reopening broke the snapshot at %s", dir)
	}
}

// 迁移没挪成的那份（比如被别的程序占着）留在平铺位置，照样能读；索引里记的是新位置。
func TestSnapshotDirFallsBackToAFlatSnapshot(t *testing.T) {
	root := t.TempDir()
	writeV5Library(t, root, []v5Game{{id: "g1", name: "Sample Quest", snaps: []string{"a000000000000001"}}})
	lib, err := ReadIndex(root)
	if err != nil {
		t.Fatal(err)
	}
	lib.Games[0].DataFolder = "Sample Quest" // 索引已经升到 v6，磁盘上却还平铺着
	s := &Store{root: root, lib: lib}
	g := s.lib.Games[0]

	dir := s.SnapshotDir(g, "a000000000000001")
	if dir != flatSnapshotPath(root, "a000000000000001") {
		t.Errorf("flat snapshot resolved to %s, want the flat folder", dir)
	}
	if got := readSave(t, dir); got != "Sample Quest a000000000000001" {
		t.Errorf("flat snapshot holds %q", got)
	}

	// 下次打开（已是当前版本的库）顺手补挪，之后就按新位置找。
	if err := s.migrate(libraryVersion); err != nil {
		t.Fatal(err)
	}
	if dir := s.SnapshotDir(g, "a000000000000001"); dir != SnapshotPath(root, g, "a000000000000001") {
		t.Errorf("after the retry snapshot resolved to %s, want the game folder", dir)
	}
	if _, err := os.Stat(flatSnapshotPath(root, "a000000000000001")); !os.IsNotExist(err) {
		t.Errorf("the flat folder should be gone after the retry, stat err = %v", err)
	}
	if got := readSave(t, s.SnapshotDir(g, "a000000000000001")); got != "Sample Quest a000000000000001" {
		t.Errorf("snapshot holds %q after the retry", got)
	}
}

// 两边都没有的快照：返回新位置，界面上照旧标「丢失」。
func TestSnapshotDirReturnsTheNewPlaceWhenNothingIsThere(t *testing.T) {
	f := open(t)
	g := f.game("Gone")
	g.DataFolder = "Gone"
	if dir := f.s.SnapshotDir(g, "c000000000000001"); dir != SnapshotPath(f.s.root, g, "c000000000000001") {
		t.Errorf("missing snapshot resolved to %s, want its place in the game folder", dir)
	}
}

func TestDataFolderName(t *testing.T) {
	g := Game{ID: "0123456789abcdef"}
	cases := map[string]string{
		"星露谷物语":               "星露谷物语",
		"以撒的结合：重生":            "以撒的结合：重生", // 全角标点是合法的
		`a:b*c?d"e<f>g|h/i\j`: "a b c d e f g h i j",
		"  spaced   out  ":    "spaced out",
		"trailing dots... ":   "trailing dots",
		"":                    "game-0123456789abcdef",
		"CON":                 "game-0123456789abcdef",
		"con.txt":             "game-0123456789abcdef",
		"COM1":                "game-0123456789abcdef",
		"0123456789abcdef":    "game-0123456789abcdef", // 长得像快照编号
		"tmp-copy":            "game-0123456789abcdef", // 和临时文件夹一个开头
	}
	for name, want := range cases {
		if got := dataFolderName(Game{ID: g.ID, Name: name}, map[string]bool{}); got != want {
			t.Errorf("dataFolderName(%q) = %q, want %q", name, got, want)
		}
	}
	// 太长的名字截到上限，截完再把两头的空白和点去掉。
	long := strings.Repeat("长", maxFolderRunes+10)
	if got := dataFolderName(Game{ID: g.ID, Name: long}, nil); len([]rune(got)) != maxFolderRunes {
		t.Errorf("long name has %d runes, want %d", len([]rune(got)), maxFolderRunes)
	}
	// 同一个位置里重名：不分大小写，后面加 (2)、(3)。
	taken := map[string]bool{"knight": true}
	if got := dataFolderName(Game{Name: "Knight"}, taken); got != "Knight (2)" {
		t.Errorf("collision = %q, want %q", got, "Knight (2)")
	}
	taken["knight (2)"] = true
	if got := dataFolderName(Game{Name: "Knight"}, taken); got != "Knight (3)" {
		t.Errorf("second collision = %q, want %q", got, "Knight (3)")
	}
}

// 第一次给游戏存备份时定下它的文件夹；重名的游戏依次往后排。
func TestAddSnapshotNamesTheGameFolder(t *testing.T) {
	f := open(t)
	first := f.game("Sample Quest")
	second := f.game("Sample Quest")
	odd := f.game("***")

	f.add(first, first.Slots[0].ID, OriginBackup, "v1", time.Now())
	f.add(second, second.Slots[0].ID, OriginBackup, "v1", time.Now())
	f.add(odd, odd.Slots[0].ID, OriginBackup, "v1", time.Now())

	got := f.get(first.ID)
	if got.DataFolder != "Sample Quest" {
		t.Errorf("first folder = %q", got.DataFolder)
	}
	if dir, meta := f.files(got, got.Snapshots[0].ID); !dir || !meta {
		t.Errorf("first snapshot files on disk: dir=%v meta=%v", dir, meta)
	}
	if filepath.Base(filepath.Dir(f.s.SnapshotDir(got, got.Snapshots[0].ID))) != "Sample Quest" {
		t.Errorf("first snapshot is at %s", f.s.SnapshotDir(got, got.Snapshots[0].ID))
	}
	if f.get(second.ID).DataFolder != "Sample Quest (2)" {
		t.Errorf("second folder = %q", f.get(second.ID).DataFolder)
	}
	if f.get(odd.ID).DataFolder != "game-"+odd.ID {
		t.Errorf("unusable name fell back to %q", f.get(odd.ID).DataFolder)
	}
	// 还没存过备份的游戏不起名。
	if f.get(f.game("Later").ID).DataFolder != "" {
		t.Error("a game without snapshots must not get a folder yet")
	}
}

// 改游戏名时文件夹跟着改；名字和别的游戏撞了就往后排。
func TestRenameGameRenamesItsFolder(t *testing.T) {
	f := open(t)
	g := f.game("Knight")
	other := f.game("Hollow Knight")
	snap := f.add(g, g.Slots[0].ID, OriginBackup, "v1", time.Now())
	f.add(other, other.Slots[0].ID, OriginBackup, "o1", time.Now())

	if err := f.s.RenameGame(g.ID, "Hollow Knight"); err != nil {
		t.Fatal(err)
	}
	got := f.get(g.ID)
	if got.Name != "Hollow Knight" || got.DataFolder != "Hollow Knight (2)" {
		t.Errorf("after rename: name %q folder %q", got.Name, got.DataFolder)
	}
	if dir, meta := f.files(got, snap.ID); !dir || !meta {
		t.Errorf("the snapshot should have moved with its folder: dir=%v meta=%v", dir, meta)
	}
	if data, err := os.ReadFile(filepath.Join(f.s.SnapshotDir(got, snap.ID), "save.dat")); err != nil || string(data) != "v1" {
		t.Errorf("snapshot content = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(f.s.SnapshotsDir(), "Knight")); !os.IsNotExist(err) {
		t.Errorf("the old folder should be gone, stat err = %v", err)
	}
}

// 删快照时新旧两处位置都清：还没挪进游戏文件夹的那份也不能留下。
func TestDeleteSnapshotClearsBothLayouts(t *testing.T) {
	f := open(t)
	g := f.game("Knight")
	snap := f.add(g, g.Slots[0].ID, OriginBackup, "v1", time.Now())
	// 假装迁移没挪动：平铺位置也放一份同样的东西。
	if err := os.MkdirAll(flatSnapshotPath(f.s.root, snap.ID), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(flatSnapshotPath(f.s.root, snap.ID)+".json", []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := f.s.DeleteSnapshot(g.ID, snap.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(flatSnapshotPath(f.s.root, snap.ID)); !os.IsNotExist(err) {
		t.Errorf("the flat folder should be deleted too, stat err = %v", err)
	}
	if _, err := os.Stat(flatSnapshotPath(f.s.root, snap.ID) + ".json"); !os.IsNotExist(err) {
		t.Errorf("the flat sidecar should be deleted too, stat err = %v", err)
	}
}
