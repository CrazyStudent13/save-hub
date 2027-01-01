//go:build windows

package store

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// lockWithoutSharing 打开一个文件，允许别的程序读它，但不许删它。它所在的文件夹就改不了名——
// 和备份文件夹正被别的程序占着是一回事。返回的函数松开这个占用。
func lockWithoutSharing(t *testing.T, path string) func() {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("open %s without sharing: %v", path, err)
	}
	return func() { syscall.CloseHandle(h) }
}

// 迁移时被占着挪不动的那份：打开不报错，照样能读；占用的程序松开后再打开就补挪。
func TestOpenLeavesABlockedSnapshotWhereItIsAndRetriesLater(t *testing.T) {
	root := t.TempDir()
	writeV5Library(t, root, []v5Game{{id: "g1", name: "Sample Quest", snaps: []string{"a000000000000001"}}})
	unlock := lockWithoutSharing(t, filepath.Join(root, "snapshots", "a000000000000001", "save.dat"))
	defer unlock()

	s, err := Open(root) // 不能因为挪不动就打不开
	if err != nil {
		t.Fatalf("Open with a blocked move: %v", err)
	}
	g := mustGame(t, s, "g1")
	if g.DataFolder != "Sample Quest" {
		t.Errorf("folder = %q, want the name to be decided anyway", g.DataFolder)
	}
	dir := s.SnapshotDir(g, "a000000000000001")
	if dir != flatSnapshotPath(root, "a000000000000001") {
		t.Errorf("blocked snapshot resolved to %s, want the flat folder", dir)
	}
	if got := readSave(t, dir); got != "Sample Quest a000000000000001" {
		t.Errorf("blocked snapshot holds %q", got)
	}

	unlock()
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	g = mustGame(t, s, "g1")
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

// 文件夹被占着改不动：名字照改，文件夹先留着，不报错；之后再改一次名就跟上了。
func TestRenameGameKeepsTheFolderWhileItIsInUse(t *testing.T) {
	f := open(t)
	g := f.game("Knight")
	snap := f.add(g, g.Slots[0].ID, OriginBackup, "v1", time.Now())
	unlock := lockWithoutSharing(t, filepath.Join(f.s.SnapshotDir(f.get(g.ID), snap.ID), "save.dat"))
	defer unlock()

	if err := f.s.RenameGame(g.ID, "Hollow Knight"); err != nil {
		t.Fatalf("a blocked folder rename must not fail the rename: %v", err)
	}
	got := f.get(g.ID)
	if got.Name != "Hollow Knight" || got.DataFolder != "Knight" {
		t.Errorf("name %q folder %q: the name changes, the folder stays", got.Name, got.DataFolder)
	}
	if readSave(t, f.s.SnapshotDir(got, snap.ID)) != "v1" {
		t.Error("the snapshot must stay readable in its old folder")
	}

	unlock()
	if err := f.s.RenameGame(g.ID, "Hollow Knight"); err != nil {
		t.Fatal(err)
	}
	got = f.get(g.ID)
	if got.DataFolder != "Hollow Knight" {
		t.Errorf("once the folder is free the next rename should catch up, folder = %q", got.DataFolder)
	}
	if readSave(t, f.s.SnapshotDir(got, snap.ID)) != "v1" {
		t.Error("the snapshot must still be readable after the folder caught up")
	}
}
