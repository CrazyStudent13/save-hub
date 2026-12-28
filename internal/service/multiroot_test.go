package service

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

func (f fixture) addMulti(name string, dirs ...string) GameView {
	f.t.Helper()
	if len(dirs) == 0 {
		f.t.Fatal("addMulti needs at least one save directory")
	}
	g, err := f.svc.store.AddGame(store.Game{
		Name:       name,
		Path:       dirs[0],
		ExtraPaths: slices.Clone(dirs[1:]),
		Source:     store.SourceManual,
		Trusted:    true,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return f.get(g.ID)
}

func (f fixture) storedSnapshot(gameID, snapshotID string) store.Snapshot {
	f.t.Helper()
	g, ok := f.svc.store.Library().Find(gameID)
	if !ok {
		f.t.Fatalf("game %s is not in the library", gameID)
	}
	snap, ok := g.Snapshot(snapshotID)
	if !ok {
		f.t.Fatalf("snapshot %s is not in the library", snapshotID)
	}
	return snap
}

func TestMultiRootBackupAndWholeRestoreRoundTrip(t *testing.T) {
	f := newFixture(t)
	saveA := filepath.Join(f.home, "app", "save")
	saveB := filepath.Join(f.home, "install", "save_b")
	f.write(filepath.Join(saveA, "slot1.dat"), "A-v1")
	f.write(filepath.Join(saveA, "slot2.dat"), "A2-v1")
	f.write(filepath.Join(saveB, "slot1.dat"), "B-v1")
	f.write(filepath.Join(saveB, "sub", "extra.dat"), "B-sub-v1")
	g := f.addMulti("TwoRoots", saveA, saveB)
	if !slices.Equal(g.ExtraPaths, []string{saveB}) {
		t.Fatalf("ExtraPaths = %v, want %v", g.ExtraPaths, []string{saveB})
	}

	back, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.Status != StatusSaved {
		t.Fatalf("backup status = %q, want saved", back.Status)
	}
	wantRoots := []store.SnapshotRoot{{Index: 0, Prefix: "save"}, {Index: 1, Prefix: "save_b"}}
	if snap := f.storedSnapshot(g.ID, back.SnapshotID); !slices.Equal(snap.Roots, wantRoots) {
		t.Fatalf("snapshot roots = %+v, want %+v", snap.Roots, wantRoots)
	}
	if got := f.snapshotContent(back.SnapshotID); got["save/slot1.dat"] != "A-v1" ||
		got["save/slot2.dat"] != "A2-v1" ||
		got["save_b/slot1.dat"] != "B-v1" ||
		got["save_b/sub/extra.dat"] != "B-sub-v1" {
		t.Errorf("snapshot content = %v", got)
	}

	// 两边都往下玩了，还删掉、新增了文件。
	f.write(filepath.Join(saveA, "slot1.dat"), "A-v2")
	f.write(filepath.Join(saveA, "new.dat"), "A-new")
	if err := os.Remove(filepath.Join(saveA, "slot2.dat")); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(saveB, "slot1.dat"), "B-v2")
	f.write(filepath.Join(saveB, "extra.dat"), "B-new")
	if err := os.RemoveAll(filepath.Join(saveB, "sub")); err != nil {
		t.Fatal(err)
	}

	res, err := f.svc.Restore(g.ID, back.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	if res.KeptID == "" {
		t.Fatal("restore must always keep a copy of the current save first")
	}
	kept := f.storedSnapshot(g.ID, res.KeptID)
	if !slices.Equal(kept.Roots, wantRoots) {
		t.Errorf("kept snapshot roots = %+v, want %+v", kept.Roots, wantRoots)
	}
	if got := f.snapshotContent(res.KeptID); got["save/slot1.dat"] != "A-v2" ||
		got["save/new.dat"] != "A-new" ||
		got["save_b/slot1.dat"] != "B-v2" ||
		got["save_b/extra.dat"] != "B-new" {
		t.Errorf("kept snapshot content = %v", got)
	}

	if got := tree(t, saveA); !slices.Equal(got, []string{"slot1.dat", "slot2.dat"}) {
		t.Errorf("save A files after restore = %v", got)
	}
	if got := tree(t, saveB); !slices.Equal(got, []string{"slot1.dat", "sub/extra.dat"}) {
		t.Errorf("save B files after restore = %v", got)
	}
	if got := f.read(filepath.Join(saveA, "slot1.dat")); got != "A-v1" {
		t.Errorf("save A slot1 = %q, want A-v1", got)
	}
	if got := f.read(filepath.Join(saveB, "slot1.dat")); got != "B-v1" {
		t.Errorf("save B slot1 = %q, want B-v1", got)
	}
	if got := neighbours(saveA); len(got) != 1 {
		t.Errorf("temporary dirs next to save A should be gone, found %v", got)
	}
	if got := neighbours(saveB); len(got) != 1 {
		t.Errorf("temporary dirs next to save B should be gone, found %v", got)
	}
}

// 备份时只有一个目录存在：快照仍记下它对应的索引，整套恢复时放回那个目录，不替不存在的目录建空壳。
func TestMultiRootBackupWithOnePresentDirRestoresByIndex(t *testing.T) {
	f := newFixture(t)
	saveA := filepath.Join(f.home, "app", "save")
	saveB := filepath.Join(f.home, "install", "save_b")
	f.write(filepath.Join(saveA, "slot1.dat"), "A-v1")
	g := f.addMulti("Partial", saveA, saveB)

	back, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantRoots := []store.SnapshotRoot{{Index: 0, Prefix: "save"}}
	if snap := f.storedSnapshot(g.ID, back.SnapshotID); !slices.Equal(snap.Roots, wantRoots) {
		t.Fatalf("snapshot roots = %+v, want %+v", snap.Roots, wantRoots)
	}
	if got := f.snapshotContent(back.SnapshotID); len(got) != 1 || got["save/slot1.dat"] != "A-v1" {
		t.Fatalf("snapshot content = %v", got)
	}
	if err := os.RemoveAll(saveA); err != nil {
		t.Fatal(err)
	}

	res, err := f.svc.Restore(g.ID, back.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	if res.KeptID != "" {
		t.Errorf("there was nothing to keep, got KeptID %q", res.KeptID)
	}
	if got := f.read(filepath.Join(saveA, "slot1.dat")); got != "A-v1" {
		t.Errorf("save A slot1 = %q, want A-v1", got)
	}
	if _, err := os.Stat(saveB); !os.IsNotExist(err) {
		t.Errorf("save B should stay absent, stat err = %v", err)
	}
}

func TestMultiRootRestoreAbortsWhenCurrentSaveCannotBeKept(t *testing.T) {
	f := newFixture(t)
	saveA := filepath.Join(f.home, "app", "save")
	saveB := filepath.Join(f.home, "install", "save_b")
	f.write(filepath.Join(saveA, "slot1.dat"), "A-v1")
	f.write(filepath.Join(saveB, "slot1.dat"), "B-v1")
	g := f.addMulti("TwoRoots", saveA, saveB)
	back, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(saveA, "slot1.dat"), "A-v2")
	f.write(filepath.Join(saveB, "slot1.dat"), "B-v2")
	big := filepath.Join(saveB, "huge.cache")
	f.write(big, "")
	if err := os.Truncate(big, MaxSourceBytes+1); err != nil {
		t.Fatal(err)
	}

	_, err = f.svc.Restore(g.ID, back.SnapshotID)
	if err == nil || !strings.Contains(err.Error(), "留底") || !strings.Contains(err.Error(), "没有改动") {
		t.Fatalf("err = %v, want the keep step to fail and say nothing was changed", err)
	}
	if got := f.read(filepath.Join(saveA, "slot1.dat")); got != "A-v2" {
		t.Errorf("save A slot1 was touched: %q", got)
	}
	if got := f.read(filepath.Join(saveB, "slot1.dat")); got != "B-v2" {
		t.Errorf("save B slot1 was touched: %q", got)
	}
	if got := f.get(g.ID).Snapshots; len(got) != 1 {
		t.Errorf("snapshots = %d, want just the original backup", len(got))
	}
	if got := neighbours(saveA); len(got) != 1 {
		t.Errorf("temporary dirs next to save A should be gone, found %v", got)
	}
	if got := neighbours(saveB); len(got) != 1 {
		t.Errorf("temporary dirs next to save B should be gone, found %v", got)
	}
}

func TestMultiRootRestoreRollsBackWhenSecondRootCannotMoveIn(t *testing.T) {
	f := newFixture(t)
	saveA := filepath.Join(f.home, "app", "save")
	saveB := filepath.Join(f.home, "install", "save_b")
	f.write(filepath.Join(saveA, "slot1.dat"), "A-v1")
	f.write(filepath.Join(saveB, "slot1.dat"), "B-v1")
	g := f.addMulti("TwoRoots", saveA, saveB)
	back, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(saveA, "slot1.dat"), "A-v2")
	f.write(filepath.Join(saveB, "slot1.dat"), "B-v2")
	f.failRename(func(oldpath, newpath string) bool {
		return oldpath == filepath.Clean(saveB+stagingSuffix) && newpath == filepath.Clean(saveB)
	})

	_, err = f.svc.Restore(g.ID, back.SnapshotID)
	if err == nil || !strings.Contains(err.Error(), "回滚") {
		t.Fatalf("err = %v, want a rolled-back restore", err)
	}
	if got := f.read(filepath.Join(saveA, "slot1.dat")); got != "A-v2" {
		t.Errorf("save A slot1 after rollback = %q, want A-v2", got)
	}
	if got := f.read(filepath.Join(saveB, "slot1.dat")); got != "B-v2" {
		t.Errorf("save B slot1 after rollback = %q, want B-v2", got)
	}
	if got := tree(t, saveA); !slices.Equal(got, []string{"slot1.dat"}) {
		t.Errorf("save A files = %v", got)
	}
	if got := tree(t, saveB); !slices.Equal(got, []string{"slot1.dat"}) {
		t.Errorf("save B files = %v", got)
	}
	if got := neighbours(saveA); len(got) != 1 {
		t.Errorf("temporary dirs next to save A should be gone, found %v", got)
	}
	if got := neighbours(saveB); len(got) != 1 {
		t.Errorf("temporary dirs next to save B should be gone, found %v", got)
	}
	kept := 0
	for _, s := range f.get(g.ID).Snapshots {
		if s.Origin == store.OriginPreRestore {
			kept++
		}
	}
	if kept != 1 {
		t.Errorf("the pre-restore copy should exist exactly once, found %d", kept)
	}
}

func TestMultiRootRestoreFilesTargetsMappedRootOnly(t *testing.T) {
	f := newFixture(t)
	saveA := filepath.Join(f.home, "app", "save")
	saveB := filepath.Join(f.home, "install", "save_b")
	f.write(filepath.Join(saveA, "slot1.dat"), "A-v1")
	f.write(filepath.Join(saveA, "slot2.dat"), "A2-v1")
	f.write(filepath.Join(saveB, "slot1.dat"), "B-v1")
	f.write(filepath.Join(saveB, "slot2.dat"), "B2-v1")
	g := f.addMulti("TwoRoots", saveA, saveB)
	back, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(saveA, "slot1.dat"), "A-v2")
	f.write(filepath.Join(saveA, "slot2.dat"), "A2-v2")
	f.write(filepath.Join(saveB, "slot1.dat"), "B-v2")
	f.write(filepath.Join(saveB, "slot2.dat"), "B2-v2")

	res, err := f.svc.RestoreFiles(g.ID, back.SnapshotID, []string{"save_b/slot1.dat"})
	if err != nil {
		t.Fatal(err)
	}
	if res.KeptID == "" {
		t.Fatal("the current save should have been kept first")
	}
	for path, want := range map[string]string{
		filepath.Join(saveA, "slot1.dat"): "A-v2",
		filepath.Join(saveA, "slot2.dat"): "A2-v2",
		filepath.Join(saveB, "slot1.dat"): "B-v1",
		filepath.Join(saveB, "slot2.dat"): "B2-v2",
	} {
		if got := f.read(path); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	if got := f.snapshotContent(res.KeptID); got["save/slot1.dat"] != "A-v2" ||
		got["save/slot2.dat"] != "A2-v2" ||
		got["save_b/slot1.dat"] != "B-v2" ||
		got["save_b/slot2.dat"] != "B2-v2" {
		t.Errorf("kept snapshot content = %v", got)
	}
	if got := neighbours(saveA); len(got) != 1 {
		t.Errorf("temporary dirs next to save A should be gone, found %v", got)
	}
	if got := neighbours(saveB); len(got) != 1 {
		t.Errorf("temporary dirs next to save B should be gone, found %v", got)
	}
}

func TestMultiRootRestoreFilesRollsBackAcrossRoots(t *testing.T) {
	f := newFixture(t)
	saveA := filepath.Join(f.home, "app", "save")
	saveB := filepath.Join(f.home, "install", "save_b")
	f.write(filepath.Join(saveA, "slot1.dat"), "A-v1")
	f.write(filepath.Join(saveB, "slot1.dat"), "B-v1")
	g := f.addMulti("TwoRoots", saveA, saveB)
	back, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(saveA, "slot1.dat"), "A-v2")
	f.write(filepath.Join(saveB, "slot1.dat"), "B-v2")
	stagedB := filepath.Join(saveB+stagingSuffix, "save_b", "slot1.dat")
	f.failRename(func(oldpath, _ string) bool {
		return oldpath == filepath.Clean(stagedB)
	})

	_, err = f.svc.RestoreFiles(g.ID, back.SnapshotID, []string{"save/slot1.dat", "save_b/slot1.dat"})
	if err == nil || !strings.Contains(err.Error(), "回滚") {
		t.Fatalf("err = %v, want a rolled-back restore", err)
	}
	if got := f.read(filepath.Join(saveA, "slot1.dat")); got != "A-v2" {
		t.Errorf("save A slot1 after rollback = %q, want A-v2", got)
	}
	if got := f.read(filepath.Join(saveB, "slot1.dat")); got != "B-v2" {
		t.Errorf("save B slot1 after rollback = %q, want B-v2", got)
	}
	if got := tree(t, saveA); !slices.Equal(got, []string{"slot1.dat"}) {
		t.Errorf("save A files = %v", got)
	}
	if got := tree(t, saveB); !slices.Equal(got, []string{"slot1.dat"}) {
		t.Errorf("save B files = %v", got)
	}
	if got := neighbours(saveA); len(got) != 1 {
		t.Errorf("temporary dirs next to save A should be gone, found %v", got)
	}
	if got := neighbours(saveB); len(got) != 1 {
		t.Errorf("temporary dirs next to save B should be gone, found %v", got)
	}
	kept := 0
	for _, s := range f.get(g.ID).Snapshots {
		if s.Origin == store.OriginPreRestore {
			kept++
		}
	}
	if kept != 1 {
		t.Errorf("the pre-restore copy should exist exactly once, found %d", kept)
	}
}

func TestMultiRootCheckDataDirRejectsExtraPathOverlap(t *testing.T) {
	f := newFixture(t)
	saveA := filepath.Join(f.home, "app", "save")
	saveB := filepath.Join(f.home, "install", "save_b")
	f.write(filepath.Join(saveA, "slot1.dat"), "A")
	f.write(filepath.Join(saveB, "slot1.dat"), "B")
	f.addMulti("TwoRoots", saveA, saveB)

	got, err := f.svc.CheckDataDir(filepath.Join(saveB, "backup"))
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblem(got, "TwoRoots 的存档目录里面") {
		t.Errorf("CheckDataDir inside extra path = %+v, want overlap problem", got)
	}
}

func TestMergeGameExtraPathsKeepsExistingOrder(t *testing.T) {
	got := mergeGameExtraPaths("save", []string{"save_b", "save_c"}, []string{"save", "save_d", "save_b", "save_e"})
	want := []string{"save_b", "save_c", "save_d", "save_e"}
	if !slices.Equal(got, want) {
		t.Fatalf("merged extra paths = %v, want %v", got, want)
	}
}
