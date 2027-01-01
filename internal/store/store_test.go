package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fixture struct {
	t *testing.T
	s *Store
}

func open(t *testing.T) fixture {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return fixture{t: t, s: s}
}

func (f fixture) game(name string) Game {
	f.t.Helper()
	g, err := f.s.AddGame(Game{Name: name, Path: filepath.Join("games", name)})
	if err != nil {
		f.t.Fatal(err)
	}
	return g
}

// get 从索引里取游戏的当前状态。
func (f fixture) get(gameID string) Game {
	f.t.Helper()
	g, ok := f.s.Library().Find(gameID)
	if !ok {
		f.t.Fatalf("game %s is not in the library", gameID)
	}
	return g
}

// stage 造一份已经复制好的临时快照目录，里面放一个文件，返回目录路径。
func (f fixture) stage(g Game, content string) string {
	f.t.Helper()
	dir, err := f.s.TempDirFor(g)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "save.dat"), []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
	return dir
}

func (f fixture) add(g Game, slotID, origin, content string, at time.Time) Snapshot {
	f.t.Helper()
	snap, err := f.s.AddSnapshot(g.ID, slotID, Snapshot{Origin: origin, CreatedAt: at}, f.stage(g, content))
	if err != nil {
		f.t.Fatal(err)
	}
	return snap
}

// files 看一份快照的目录和元数据在不在磁盘上。g 要是这款游戏在库里时的样子：
// 快照放在它的文件夹下面。游戏已经移出库的，拿移出之前取到的副本。
func (f fixture) files(g Game, id string) (dir, meta bool) {
	f.t.Helper()
	info, errDir := os.Stat(f.s.SnapshotDir(g, id))
	_, errMeta := os.Stat(MetaPath(f.s.root, g, id))
	return errDir == nil && info.IsDir(), errMeta == nil
}

func TestOpenFresh(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	lib := s.Library()
	if lib.Version != libraryVersion || lib.Games == nil || lib.Ignored == nil {
		t.Fatalf("fresh library = %+v, want version %d and non-nil slices", lib, libraryVersion)
	}
	if info, err := os.Stat(s.SnapshotsDir()); err != nil || !info.IsDir() {
		t.Fatalf("snapshots dir missing: %v", err)
	}
}

// 更新版本的 SaveHub 建的库：打开时连 snapshots 目录都不建，一个字节都不写。
func TestOpenNewerLibraryCreatesNoDirectories(t *testing.T) {
	root := t.TempDir()
	lib := map[string]any{
		"version": libraryVersion + 1,
		"games": []any{map[string]any{
			"id": "abc", "name": "Newer", "path": "p", "slots": []any{}, "snapshots": []any{},
		}},
	}
	data, err := json.Marshal(lib)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(IndexPath(root), data, 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := Open(root)
	if err != nil {
		t.Fatalf("a newer library must still open: %v", err)
	}
	if !errors.Is(s.ReadOnly(), ErrNewerLibrary) {
		t.Fatalf("ReadOnly() = %v, want ErrNewerLibrary", s.ReadOnly())
	}
	if _, err := os.Stat(filepath.Join(root, snapshotsDir)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the snapshots dir must not be created for a read-only library, stat err = %v", err)
	}
	if got, err := os.ReadFile(IndexPath(root)); err != nil || string(got) != string(data) {
		t.Errorf("the index changed: %s (err %v)", got, err)
	}
}

func TestOpenRejectsCorruptIndex(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, indexName), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root); err == nil {
		t.Fatal("Open should fail on a corrupt index instead of silently starting over")
	}
}

func TestOneSlotOneSnapshot(t *testing.T) {
	f := open(t)
	g := f.game("Hollow Knight")
	slot := g.Slots[0]

	first := f.add(g, slot.ID, OriginBackup, "v1", time.Now())
	second := f.add(g, slot.ID, OriginBackup, "v2", time.Now().Add(time.Second))

	got := f.get(g.ID)
	if len(got.Slots) != defaultSlots {
		t.Fatalf("default slots = %d, want %d", len(got.Slots), defaultSlots)
	}
	if len(got.Snapshots) != 2 {
		t.Fatalf("snapshots = %d, want 2: the one pushed out must be kept, not deleted", len(got.Snapshots))
	}
	cur, ok := got.Snapshot(second.ID)
	if !ok || cur.SlotID != slot.ID || cur.Origin != OriginBackup {
		t.Errorf("slot should now hold the second snapshot, got %+v ok=%v", cur, ok)
	}
	old, ok := got.Snapshot(first.ID)
	if !ok || old.SlotID != "" || old.Origin != OriginReplaced {
		t.Errorf("first snapshot should be kept with origin replaced, got %+v ok=%v", old, ok)
	}
	for _, id := range []string{first.ID, second.ID} {
		if dir, m := f.files(got, id); !dir || !m {
			t.Errorf("snapshot %s should have both its folder and metadata on disk (dir=%v meta=%v)", id, dir, m)
		}
	}

	// 没复制完留下的临时目录不该留着。
	entries, _ := os.ReadDir(f.s.SnapshotsDir())
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "tmp-") {
			t.Errorf("leftover temp dir %s", e.Name())
		}
	}

	// 元数据要自足：不查索引也能知道这是哪个游戏、哪个插槽。
	data, err := os.ReadFile(MetaPath(f.s.root, got, second.ID))
	if err != nil {
		t.Fatal(err)
	}
	var meta sidecar
	if err := json.Unmarshal(data, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Game.Name != "Hollow Knight" || meta.Slot == nil || meta.Slot.ID != slot.ID || meta.Snapshot.Hash != second.Hash {
		t.Errorf("sidecar = %+v", meta)
	}
}

func TestKeptIsCapped(t *testing.T) {
	f := open(t)
	g := f.game("Cap")
	slot := g.Slots[0]
	base := time.Now().Add(-time.Hour)

	current := f.add(g, slot.ID, OriginBackup, "current", base)
	var kept []Snapshot
	for i := range KeptLimit + 3 {
		kept = append(kept, f.add(g, "", OriginPreRestore, "pre", base.Add(time.Duration(i)*time.Minute)))
	}

	got := f.get(g.ID)
	if len(got.Snapshots) != KeptLimit+1 {
		t.Fatalf("snapshots = %d, want %d kept + 1 in the slot", len(got.Snapshots), KeptLimit)
	}
	for i, snap := range kept {
		_, stillThere := got.Snapshot(snap.ID)
		dir, meta := f.files(got, snap.ID)
		wantThere := i >= 3 // 最旧的三份被淘汰
		if stillThere != wantThere {
			t.Errorf("kept snapshot %d: in index = %v, want %v", i, stillThere, wantThere)
		}
		if dir != wantThere || meta != wantThere {
			t.Errorf("kept snapshot %d: files on disk dir=%v meta=%v, want %v", i, dir, meta, wantThere)
		}
	}
	if cur, ok := got.Snapshot(current.ID); !ok || cur.SlotID != slot.ID {
		t.Error("the snapshot sitting in the slot must never be pruned")
	}
}

func TestAddSnapshotRejectsUnknownTargets(t *testing.T) {
	f := open(t)
	g := f.game("X")
	if _, err := f.s.AddSnapshot("nope", "", Snapshot{}, f.stage(g, "x")); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown game: err = %v, want ErrNotFound", err)
	}
	if _, err := f.s.AddSnapshot(g.ID, "nope", Snapshot{}, f.stage(g, "x")); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown slot: err = %v, want ErrNotFound", err)
	}
}

func TestDeleteSnapshot(t *testing.T) {
	f := open(t)
	g := f.game("Del")
	snap := f.add(g, g.Slots[0].ID, OriginBackup, "x", time.Now())

	if err := f.s.DeleteSnapshot(g.ID, snap.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.get(g.ID).Snapshot(snap.ID); ok {
		t.Error("snapshot still in index")
	}
	if dir, m := f.files(f.get(g.ID), snap.ID); dir || m {
		t.Error("snapshot files still on disk")
	}
	if err := f.s.DeleteSnapshot(g.ID, snap.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: err = %v, want ErrNotFound", err)
	}
}

func TestSlotOperations(t *testing.T) {
	f := open(t)
	g := f.game("Slots")
	first := g.Slots[0]

	second, err := f.s.AddSlot(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := f.get(g.ID)
	if second.Name != "存档 2" || len(got.Slots) != 2 {
		t.Errorf("added slot = %+v, game now has %d slots", second, len(got.Slots))
	}

	snap := f.add(g, second.ID, OriginBackup, "x", time.Now())
	if err := f.s.RemoveSlot(g.ID, second.ID); err == nil {
		t.Error("removing a slot that still holds a snapshot should fail")
	}
	if err := f.s.RenameSlot(g.ID, second.ID, "  通关前  "); err != nil {
		t.Fatal(err)
	}
	renamed, ok := f.get(g.ID).Slot(second.ID)
	if !ok || renamed.Name != "通关前" {
		t.Errorf("renamed slot = %+v ok=%v", renamed, ok)
	}
	if err := f.s.RenameSlot(g.ID, first.ID, "   "); err == nil {
		t.Error("blank slot name should be rejected")
	}

	// 删掉存档后存档位才能移除，但最后一个不能移除。
	if err := f.s.DeleteSnapshot(g.ID, snap.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RemoveSlot(g.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RemoveSlot(g.ID, first.ID); err == nil {
		t.Error("the last remaining slot must not be removable")
	}
	if got := f.get(g.ID); len(got.Slots) != 1 || got.Slots[0].ID != first.ID {
		t.Errorf("slots left = %+v, want only the first", got.Slots)
	}
}

// 新增存档位的默认名要跳过已经被占用的名字。
func TestAddSlotSkipsTakenNames(t *testing.T) {
	f := open(t)
	g := f.game("Names")
	if err := f.s.RenameSlot(g.ID, g.Slots[0].ID, "存档 2"); err != nil {
		t.Fatal(err)
	}
	added, err := f.s.AddSlot(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if added.Name != "存档 3" {
		t.Errorf("added slot named %q, want 存档 3", added.Name)
	}
}

// 老版本的库（3 个「插槽 N」）打开时收到现在的样子：只留一个装当前备份的存档位，版本升到 4。
func TestUpgradeFromV1(t *testing.T) {
	root := t.TempDir()
	old := `{
	  "version": 1,
	  "games": [{
	    "id": "g1", "name": "Old Game", "path": "games\\old", "source": "auto",
	    "slots": [
	      {"id": "s1", "name": "插槽 1"},
	      {"id": "s2", "name": "通关前"},
	      {"id": "s3", "name": "插槽 3"}
	    ],
	    "snapshots": [{"id": "snap1", "gameId": "g1", "slotId": "s1", "origin": "backup", "createdAt": "2026-01-02T15:04:05Z", "hash": "h"}]
	  }],
	  "categories": ["RPG"],
	  "ignored": []
	}`
	if err := os.WriteFile(filepath.Join(root, indexName), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	g, ok := s.Library().Find("g1")
	if !ok {
		t.Fatal("game g1 is missing")
	}
	if len(g.Slots) != 1 || g.Slots[0].ID != "s1" {
		t.Errorf("slots = %+v, want just the one holding the current backup (s1)", g.Slots)
	}
	if snap, ok := g.SnapshotInSlot("s1"); !ok || snap.ID != "snap1" {
		t.Errorf("the snapshot should still be in slot s1: %+v %v", snap, ok)
	}
	if s.Library().Version != libraryVersion {
		t.Errorf("version = %d, want %d", s.Library().Version, libraryVersion)
	}

	var onDisk struct {
		Version int `json:"version"`
	}
	data, err := os.ReadFile(filepath.Join(root, indexName))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk.Version != libraryVersion {
		t.Errorf("version on disk = %d, want %d", onDisk.Version, libraryVersion)
	}
	again, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	g2, _ := again.Library().Find("g1")
	if len(g2.Slots) != 1 || g2.Slots[0].ID != "s1" {
		t.Fatalf("reopening changed the slots: %+v", g2.Slots)
	}
}

func TestRemoveGame(t *testing.T) {
	f := open(t)
	g := f.game("Gone")
	snap := f.add(g, g.Slots[0].ID, OriginBackup, "x", time.Now())

	if err := f.s.RemoveGame(g.ID, false); err == nil {
		t.Fatal("removing a game that still has snapshots should fail without deleteSnapshots")
	}
	if _, ok := f.s.Library().Find(g.ID); !ok {
		t.Fatal("game was removed although the call failed")
	}
	before := f.get(g.ID)
	if err := f.s.RemoveGame(g.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.s.Library().Find(g.ID); ok {
		t.Error("game still in index")
	}
	if dir, _ := f.files(before, snap.ID); dir {
		t.Error("snapshot folder still on disk")
	}
	if err := f.s.RemoveGame(g.ID, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("second remove: err = %v, want ErrNotFound", err)
	}
}

func TestIgnoreDedupes(t *testing.T) {
	f := open(t)
	for range 2 {
		if err := f.s.Ignore(`c:\a\b`); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.s.Library().Ignored; len(got) != 1 {
		t.Errorf("ignored = %v, want one entry", got)
	}
}

func TestUnignore(t *testing.T) {
	f := open(t)
	for _, p := range []string{`c:\a\b`, `c:\a\c`} {
		if err := f.s.Ignore(p); err != nil {
			t.Fatal(err)
		}
	}
	// 拿掉一个不在列表里的路径也照常成功，列表不变。
	if err := f.s.Unignore(`c:\zzz`); err != nil {
		t.Fatal(err)
	}
	if got := f.s.Library().Ignored; len(got) != 2 {
		t.Errorf("unignoring an unknown path changed the list: %v", got)
	}
	for range 2 { // 重复拿掉同一个也没事
		if err := f.s.Unignore(`c:\a\b`); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.s.Library().Ignored; len(got) != 1 || got[0] != `c:\a\c` {
		t.Errorf("ignored = %v, want only c:\\a\\c", got)
	}
}

func TestFailedUpdateChangesNothing(t *testing.T) {
	f := open(t)
	g := f.game("Keep")
	indexPath := filepath.Join(f.s.Root(), indexName)
	before, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err = f.s.Update(func(l *Library) error {
		l.game(g.ID).Name = "changed"
		l.Games = nil
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	after, _ := os.ReadFile(indexPath)
	if string(before) != string(after) {
		t.Error("index file changed although the update failed")
	}
	if got := f.get(g.ID); got.Name != "Keep" {
		t.Errorf("in-memory library changed: %+v", got)
	}
}

func TestReopenKeepsEverything(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{t: t, s: s}
	g := f.game("Persist")
	f.add(g, g.Slots[0].ID, OriginBackup, "x", time.Now())
	if err := s.Ignore(`/x/y`); err != nil {
		t.Fatal(err)
	}

	again, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(s.Library())
	got, _ := json.Marshal(again.Library())
	if string(want) != string(got) {
		t.Errorf("library after reopen differs:\n%s\n%s", want, got)
	}
	raw, _ := os.ReadFile(filepath.Join(root, indexName))
	if strings.Contains(string(raw), "null") {
		t.Errorf("index contains null, the frontend expects arrays:\n%s", raw)
	}
}

func TestUpdateNeverWritesNull(t *testing.T) {
	f := open(t)
	g := f.game("Nil")
	err := f.s.Update(func(l *Library) error {
		l.game(g.ID).ExeNames = nil
		l.game(g.ID).Snapshots = nil
		l.game(g.ID).Slots = nil
		l.Ignored = nil
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got := f.get(g.ID)
	if got.ExeNames == nil || got.Snapshots == nil || got.Slots == nil || f.s.Library().Ignored == nil {
		t.Errorf("a callback that sets nil must not leak null into the library: %+v", got)
	}
	raw, _ := os.ReadFile(filepath.Join(f.s.Root(), indexName))
	if strings.Contains(string(raw), "null") {
		t.Errorf("index contains null:\n%s", raw)
	}
}

func TestBrokenStoreRefusesEverything(t *testing.T) {
	cause := errors.New("disk on fire")
	s := Broken(cause)
	f := fixture{t: t, s: s}
	g := Game{ID: "g", Slots: []Slot{{ID: "s", Name: "插槽 1"}}}

	if !errors.Is(s.Err(), cause) {
		t.Errorf("Err() = %v, want the cause", s.Err())
	}
	if _, err := s.TempDirFor(g); !errors.Is(err, cause) {
		t.Errorf("TempDirFor: %v", err)
	}
	if err := s.Update(func(*Library) error {
		t.Error("the callback must not run on a broken store")
		return nil
	}); !errors.Is(err, cause) {
		t.Errorf("Update: %v", err)
	}
	if got, err := s.AddGame(g); !errors.Is(err, cause) {
		t.Errorf("AddGame = %+v, %v, want the cause", got, err)
	}
	for name, call := range map[string]func() error{
		"RenameGame":     func() error { return s.RenameGame("g", "x") },
		"SetExeNames":    func() error { return s.SetExeNames("g", nil) },
		"RemoveGame":     func() error { return s.RemoveGame("g", true) },
		"Ignore":         func() error { return s.Ignore(`/x`) },
		"Unignore":       func() error { return s.Unignore(`/x`) },
		"AddSlot":        func() error { _, err := s.AddSlot("g"); return err },
		"RenameSlot":     func() error { return s.RenameSlot("g", "s", "x") },
		"RemoveSlot":     func() error { return s.RemoveSlot("g", "s") },
		"AddSnapshot":    func() error { _, err := s.AddSnapshot("g", "s", Snapshot{}, "tmp"); return err },
		"DeleteSnapshot": func() error { return s.DeleteSnapshot("g", "snap") },
		"ClearKept":      func() error { _, err := s.ClearKept("g"); return err },
	} {
		if err := call(); !errors.Is(err, cause) {
			t.Errorf("%s on a broken store: %v, want the cause", name, err)
		}
	}
	if got := f.s.Library().Games; got != nil {
		t.Errorf("a broken store should hold no games, got %+v", got)
	}
}

func TestSetInfoSourcePriority(t *testing.T) {
	g := &Game{}
	g.SetInfoSource(InfoFieldName, InfoSourceSteam)
	g.SetInfoSource(InfoFieldName, InfoSourceCatalog)
	if got := g.InfoSources[InfoFieldName]; got != InfoSourceSteam {
		t.Errorf("InfoSources = %v, want steam to win over catalog", g.InfoSources)
	}
	g.SetInfoSource(InfoFieldName, InfoSourceManual)
	if got := g.InfoSources[InfoFieldName]; got != InfoSourceManual {
		t.Errorf("InfoSources = %v, want manual to override steam", g.InfoSources)
	}
	g.SetInfoSource(InfoFieldName, InfoSourceSteam)
	if got := g.InfoSources[InfoFieldName]; got != InfoSourceManual {
		t.Errorf("InfoSources = %v, want manual kept over steam", g.InfoSources)
	}
}

func TestRenameGameMarksNameSourceManual(t *testing.T) {
	f := open(t)
	g := f.game("Old")
	if err := f.s.RenameGame(g.ID, "New"); err != nil {
		t.Fatal(err)
	}
	got := f.get(g.ID)
	if got.InfoSources[InfoFieldName] != InfoSourceManual {
		t.Errorf("InfoSources = %v, want name from manual", got.InfoSources)
	}
}

func TestCleanTempDirsRemovesOnlyTempFolders(t *testing.T) {
	f := open(t)
	g := f.game("Tidy")
	snap := f.add(g, g.Slots[0].ID, OriginBackup, "save", time.Now())
	dir := f.s.SnapshotsDir()

	// 程序在备份和迁移做到一半时被杀掉，会留下这两种临时文件夹。
	for _, name := range []string{"tmp-1234", "tmp-migrate-5678"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name, "part.dat"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 名字像临时文件夹的普通文件，和不相关的文件夹，都不是它的事。
	stray := filepath.Join(dir, "tmp-notadir")
	if err := os.WriteFile(stray, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "unrelated", "save.dat")
	if err := os.MkdirAll(filepath.Dir(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := f.s.CleanTempDirs(); got != 2 {
		t.Errorf("CleanTempDirs() = %d, want 2", got)
	}
	for _, name := range []string{"tmp-1234", "tmp-migrate-5678"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s should be removed, stat err = %v", name, err)
		}
	}
	for _, p := range []string{stray, other} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s should stay: %v", p, err)
		}
	}
	if dirThere, metaThere := f.files(f.get(g.ID), snap.ID); !dirThere || !metaThere {
		t.Errorf("the real snapshot must stay: dir=%v meta=%v", dirThere, metaThere)
	}
	if got := f.s.CleanTempDirs(); got != 0 {
		t.Errorf("a second CleanTempDirs() = %d, want 0", got)
	}
	if got := Broken(errors.New("x")).CleanTempDirs(); got != 0 {
		t.Errorf("CleanTempDirs on a broken store = %d, want 0", got)
	}
}

// 更新版本的 SaveHub 建的库照样能打开、能看，但一个字节都不许写：
// 旧版本写下去会把它不认识的字段丢掉。
func TestOpenNewerLibraryIsReadOnly(t *testing.T) {
	root := t.TempDir()
	index := filepath.Join(root, indexName)
	lib := map[string]any{
		"version":     libraryVersion + 1,
		"futureField": "keep me",
		"games": []any{map[string]any{
			"id": "abc", "name": "Newer", "path": "p", "futureOnly": true, "slots": []any{}, "snapshots": []any{},
		}},
	}
	data, err := json.Marshal(lib)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, snapshotsDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(index, data, 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := Open(root)
	if err != nil {
		t.Fatalf("a newer library must still open: %v", err)
	}
	if !errors.Is(s.ReadOnly(), ErrNewerLibrary) {
		t.Fatalf("ReadOnly() = %v, want ErrNewerLibrary", s.ReadOnly())
	}
	if msg := s.ReadOnly().Error(); !strings.Contains(msg, "请升级 SaveHub") {
		t.Errorf("the reason should tell the user to upgrade: %q", msg)
	}
	if games := s.Library().Games; len(games) != 1 || games[0].ID != "abc" {
		t.Errorf("games = %+v, want the one game still readable", games)
	}

	// 写操作一律拒绝。
	if err := s.Update(func(*Library) error {
		t.Error("the callback must not run on a read-only store")
		return nil
	}); !errors.Is(err, ErrNewerLibrary) {
		t.Errorf("Update on a newer library: %v", err)
	}
	if _, err := s.TempDirFor(Game{}); !errors.Is(err, ErrNewerLibrary) {
		t.Errorf("TempDirFor on a newer library: %v", err)
	}
	for name, call := range map[string]func() error{
		"AddGame":        func() error { _, err := s.AddGame(Game{Name: "x"}); return err },
		"RenameGame":     func() error { return s.RenameGame("abc", "x") },
		"SetLaunchExe":   func() error { return s.SetLaunchExe("abc", "x.exe") },
		"DeleteSnapshot": func() error { return s.DeleteSnapshot("abc", "snap") },
		"ClearKept":      func() error { _, err := s.ClearKept("abc"); return err },
		"RemoveGame":     func() error { return s.RemoveGame("abc", true) },
		"Ignore":         func() error { return s.Ignore(`p`) },
	} {
		if err := call(); !errors.Is(err, ErrNewerLibrary) {
			t.Errorf("%s on a newer library: %v, want ErrNewerLibrary", name, err)
		}
	}
	// 索引原样没动，新版本自己的字段还在；快照目录里也没多出东西。
	if got, err := os.ReadFile(index); err != nil || string(got) != string(data) {
		t.Errorf("the index changed: %s (err %v)", got, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(root, snapshotsDir)); len(entries) != 0 {
		t.Errorf("snapshots dir = %v, want nothing created", entries)
	}

	// 当前版本的库照常可写。
	f := open(t)
	if f.s.ReadOnly() != nil {
		t.Errorf("a current library is writable, ReadOnly() = %v", f.s.ReadOnly())
	}
	g := f.game("Normal")
	if err := f.s.SetLaunchExe(g.ID, "game.exe"); err != nil {
		t.Errorf("SetLaunchExe on a current library: %v", err)
	}
	if got := f.get(g.ID).LaunchExe; got != "game.exe" {
		t.Errorf("LaunchExe = %q, want it remembered", got)
	}
	if err := f.s.SetLaunchExe(g.ID, ""); err != nil || f.get(g.ID).LaunchExe != "" {
		t.Errorf("clearing LaunchExe: %q, %v", f.get(g.ID).LaunchExe, err)
	}
	if err := f.s.SetLaunchExe("no-such-game", "game.exe"); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetLaunchExe on an unknown game: %v, want ErrNotFound", err)
	}
}
