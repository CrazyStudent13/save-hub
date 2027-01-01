//go:build windows

package service

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// lockForWrite 打开一个文件，谁的共享都不给：别的程序连读都读不了，复制到一半就会失败，
// 和文件正被别的程序独占是一回事。返回的函数松开这个占用。
func lockForWrite(t *testing.T, path string) func() {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("open %s exclusively: %v", path, err)
	}
	return func() { syscall.CloseHandle(h) }
}

// 复制到一半失败（源文件被别的程序独占）：源原封不动，记录照旧，目标不留半搬的东西。
func TestMoveInstallLeavesSourceIntactWhenACopyFails(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "elsewhere", "BraveGame")
	f.write(filepath.Join(install, "BraveGame.exe"), "exe")
	f.write(filepath.Join(install, "data", "big.dat"), "core")
	added, err := f.svc.AddGameFromFolder(install, "", "")
	if err != nil {
		t.Fatal(err)
	}
	common := filepath.Join(f.svc.store.Root(), "common")
	unlock := lockForWrite(t, filepath.Join(install, "data", "big.dat"))
	defer unlock()

	if _, err := f.svc.MoveInstallToGamesDir(added.Game.ID); err == nil || !strings.Contains(err.Error(), "复制游戏文件失败") {
		unlock()
		t.Fatalf("MoveInstallToGamesDir err = %v, want the copy to fail", err)
	}
	unlock() // 松开占用再核对：源一个字节没动。
	if got := f.read(filepath.Join(install, "data", "big.dat")); got != "core" {
		t.Errorf("the source changed: %q", got)
	}
	if got := f.get(added.Game.ID); got.InstallDir != install || got.InGamesDir {
		t.Errorf("the record must still point at the old dir: install %q inGamesDir %v", got.InstallDir, got.InGamesDir)
	}
	if entries, err := os.ReadDir(common); err != nil || len(entries) != 0 {
		t.Errorf("files left in the games dir = %v, %v; want none", entries, err)
	}
}
