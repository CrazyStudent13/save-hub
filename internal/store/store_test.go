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

// stage 伪造一个已经打好包的临时压缩包，返回它的路径。
func (f fixture) stage(content string) string {
	f.t.Helper()
	file, err := f.s.TempFile()
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := file.WriteString(content); err != nil {
		f.t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		f.t.Fatal(err)
	}
	return file.Name()
}

func (f fixture) add(g Game, slotID, origin, content string, at time.Time) Snapshot {
	f.t.Helper()
	snap, err := f.s.AddSnapshot(g.ID, slotID, Snapshot{Origin: origin, CreatedAt: at}, f.stage(content))
	if err != nil {
		f.t.Fatal(err)
	}
	return snap
}

func (f fixture) files(id string) (zip, meta bool) {
	f.t.Helper()
	_, errZip := os.Stat(filepath.Join(f.s.SnapshotsDir(), id+".zip"))
	_, errMeta := os.Stat(filepath.Join(f.s.SnapshotsDir(), id+".json"))
	return errZip == nil, errMeta == nil
}

func TestOpenFresh(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	lib := s.Library()
	if lib.Version != 1 || lib.Games == nil || lib.Ignored == nil {
		t.Fatalf("fresh library = %+v, want version 1 and non-nil slices", lib)
	}
	if info, err := os.Stat(s.SnapshotsDir()); err != nil || !info.IsDir() {
		t.Fatalf("snapshots dir missing: %v", err)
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
	if len(got.Slots) != 3 {
		t.Fatalf("default slots = %d, want 3", len(got.Slots))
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
		if z, m := f.files(id); !z || !m {
			t.Errorf("snapshot %s should have both its archive and metadata on disk (zip=%v meta=%v)", id, z, m)
		}
	}

	// 没打完包留下的临时文件不该留着。
	entries, _ := os.ReadDir(f.s.SnapshotsDir())
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "tmp-") {
			t.Errorf("leftover temp file %s", e.Name())
		}
	}

	// 元数据要自足：不查索引也能知道这是哪个游戏、哪个插槽。
	data, err := os.ReadFile(filepath.Join(f.s.SnapshotsDir(), second.ID+".json"))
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
		zip, meta := f.files(snap.ID)
		wantThere := i >= 3 // 最旧的三份被淘汰
		if stillThere != wantThere {
			t.Errorf("kept snapshot %d: in index = %v, want %v", i, stillThere, wantThere)
		}
		if zip != wantThere || meta != wantThere {
			t.Errorf("kept snapshot %d: files on disk zip=%v meta=%v, want %v", i, zip, meta, wantThere)
		}
	}
	if cur, ok := got.Snapshot(current.ID); !ok || cur.SlotID != slot.ID {
		t.Error("the snapshot sitting in the slot must never be pruned")
	}
}

func TestAddSnapshotRejectsUnknownTargets(t *testing.T) {
	f := open(t)
	g := f.game("X")
	if _, err := f.s.AddSnapshot("nope", "", Snapshot{}, f.stage("x")); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown game: err = %v, want ErrNotFound", err)
	}
	if _, err := f.s.AddSnapshot(g.ID, "nope", Snapshot{}, f.stage("x")); !errors.Is(err, ErrNotFound) {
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
	if z, m := f.files(snap.ID); z || m {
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

	fourth, err := f.s.AddSlot(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := f.get(g.ID)
	if fourth.Name != "插槽 4" || len(got.Slots) != 4 {
		t.Errorf("added slot = %+v, game now has %d slots", fourth, len(got.Slots))
	}

	snap := f.add(g, fourth.ID, OriginBackup, "x", time.Now())
	if err := f.s.RemoveSlot(g.ID, fourth.ID); err == nil {
		t.Error("removing a slot that still holds a snapshot should fail")
	}
	if err := f.s.RenameSlot(g.ID, fourth.ID, "  通关前  "); err != nil {
		t.Fatal(err)
	}
	renamed, ok := f.get(g.ID).Slot(fourth.ID)
	if !ok || renamed.Name != "通关前" {
		t.Errorf("renamed slot = %+v ok=%v", renamed, ok)
	}
	if err := f.s.RenameSlot(g.ID, first.ID, "   "); err == nil {
		t.Error("blank slot name should be rejected")
	}

	// 删掉存档后插槽才能移除，但最后一个插槽不能移除。
	if err := f.s.DeleteSnapshot(g.ID, snap.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{g.Slots[2].ID, g.Slots[1].ID, fourth.ID} {
		if err := f.s.RemoveSlot(g.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.s.RemoveSlot(g.ID, first.ID); err == nil {
		t.Error("the last remaining slot must not be removable")
	}
	if got := f.get(g.ID); len(got.Slots) != 1 || got.Slots[0].ID != first.ID {
		t.Errorf("slots left = %+v, want only the first", got.Slots)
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
	if err := f.s.RemoveGame(g.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.s.Library().Find(g.ID); ok {
		t.Error("game still in index")
	}
	if z, _ := f.files(snap.ID); z {
		t.Error("snapshot archive still on disk")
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
	if _, err := s.TempFile(); !errors.Is(err, cause) {
		t.Errorf("TempFile: %v", err)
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
