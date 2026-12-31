package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

// reopenAsNewer 把当前库的版本号改高一位再重新打开，冒充「更新版本的 SaveHub 建的库」。
func (f fixture) reopenAsNewer() {
	f.t.Helper()
	path := store.IndexPath(f.svc.store.Root())
	data, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	var lib map[string]any
	if err := json.Unmarshal(data, &lib); err != nil {
		f.t.Fatal(err)
	}
	lib["version"] = int(lib["version"].(float64)) + 1
	data, err = json.Marshal(lib)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		f.t.Fatal(err)
	}
	st, err := store.Open(f.svc.store.Root())
	if err != nil {
		f.t.Fatal(err)
	}
	f.svc.store.Adopt(st)
	if !errors.Is(f.svc.store.ReadOnly(), store.ErrNewerLibrary) {
		f.t.Fatalf("ReadOnly() = %v, want ErrNewerLibrary", f.svc.store.ReadOnly())
	}
}

// 库是更新版本建的：列表和备份照常能看；备份、恢复、清理在动任何东西之前就被拦下，
// 提示里带着升级提醒，本地存档和备份原样。
func TestNewerLibraryIsReadOnly(t *testing.T) {
	f := newFixture(t)
	g := f.newUnityGame("Pikmin", "v1")
	backup := f.backup(g)
	f.reopenAsNewer()

	// 能看：列表、备份里的文件、存储概况（概况里带着提醒，界面挂在顶上）。
	games, err := f.svc.ListGames()
	if err != nil || len(games) != 1 {
		t.Fatalf("ListGames = %d games, %v; want the library still readable", len(games), err)
	}
	if files, err := f.svc.SnapshotFiles(g.ID, backup.SnapshotID); err != nil || len(files) == 0 {
		t.Errorf("SnapshotFiles = %v, %v; want the backup still readable", files, err)
	}
	info, err := f.svc.Storage()
	if err != nil || !strings.Contains(info.Notice, "请升级 SaveHub") {
		t.Errorf("Storage() = %+v, %v; want a notice telling the user to upgrade", info, err)
	}

	// 会动到游戏存档的几件事：都带着同一句提醒被拒。
	saveDir, snapDir := g.Path, f.svc.store.SnapshotDir(backup.SnapshotID)
	before := tree(t, saveDir)
	for name, call := range map[string]func() error{
		"SyncBackup":   func() error { _, err := f.svc.SyncBackup(g.ID); return err },
		"Backup":       func() error { _, err := f.svc.Backup(g.ID, g.Slots[0].ID); return err },
		"Restore":      func() error { _, err := f.svc.Restore(g.ID, backup.SnapshotID); return err },
		"RestoreFiles": func() error { _, err := f.svc.RestoreFiles(g.ID, backup.SnapshotID, []string{"slot1.dat"}); return err },
		"PurgeGame":    func() error { _, err := f.svc.PurgeGame(g.ID); return err },
	} {
		if err := call(); !errors.Is(err, store.ErrNewerLibrary) {
			t.Errorf("%s on a newer library: %v, want ErrNewerLibrary", name, err)
		}
	}
	if !slices.Equal(tree(t, saveDir), before) {
		t.Errorf("the local save dir changed: %v, want %v", tree(t, saveDir), before)
	}
	if _, err := os.Stat(snapDir); err != nil {
		t.Errorf("the snapshot must stay: %v", err)
	}

	// 改库的、往外发的也一样：嗅探入不了库，推送在联网之前就拒绝，AI 解读不白花钱。
	for name, call := range map[string]func() error{
		"Refresh":              func() error { _, err := f.svc.Refresh(); return err },
		"DeleteSnapshot":       func() error { return f.svc.DeleteSnapshot(g.ID, backup.SnapshotID) },
		"ClearKept":            func() error { return f.svc.ClearKept(g.ID) },
		"RemoveGame":           func() error { return f.svc.RemoveGame(g.ID, true) },
		"RenameGame":           func() error { return f.svc.RenameGame(g.ID, "x") },
		"SetLaunchExe":         func() error { return f.svc.SetLaunchExe(g.ID, "x.exe") },
		"PushGameInfo":         func() error { _, err := f.svc.PushGameInfo(g.ID); return err },
		"PushSteamLibraryInfo": func() error { _, err := f.svc.PushSteamLibraryInfo(); return err },
		"AnalyzeSlot":          func() error { _, err := f.svc.AnalyzeSlot(g.ID, backup.SnapshotID, "slot1"); return err },
	} {
		if err := call(); !errors.Is(err, store.ErrNewerLibrary) {
			t.Errorf("%s on a newer library: %v, want ErrNewerLibrary", name, err)
		}
	}
	if got := len(f.svc.store.Library().Games); got != 1 {
		t.Errorf("games = %d, want the library left alone", got)
	}

	// 启动时的清扫连临时文件夹也不动。
	leftover := filepath.Join(f.svc.store.SnapshotsDir(), "tmp-leftover", "part.dat")
	f.write(leftover, "x")
	f.svc.CleanLeftovers()
	if _, err := os.Stat(leftover); err != nil {
		t.Errorf("CleanLeftovers must not touch a read-only library: %v", err)
	}

	// 换到一个正常版本的库以后照常可写：只读状态跟着库走，不留在服务里。
	other := filepath.Join(f.home, "other-data")
	st, err := store.Open(other)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.store.Adopt(st)
	if f.svc.store.ReadOnly() != nil {
		t.Fatalf("a current library must be writable, ReadOnly() = %v", f.svc.store.ReadOnly())
	}
	if _, err := f.svc.AddGame(f.newSaveDir("Another", "save")); err != nil {
		t.Errorf("AddGame on a current library: %v", err)
	}
	if info, err := f.svc.Storage(); err != nil || info.Notice != "" {
		t.Errorf("Storage() = %+v, %v; want no notice on a current library", info, err)
	}
}
