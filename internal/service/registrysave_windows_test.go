//go:build windows

package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"

	"github.com/CrazyStudent13/save-hub/internal/store"
	"github.com/CrazyStudent13/save-hub/internal/unityprefs"
)

// newRegistryGame 在真实的 HKCU 下建一个临时 PlayerPrefs 键，并把它作为一款
// 注册表存档游戏加进库。测试结束后删掉这个键和它的厂商键。
func newRegistryGame(t *testing.T, f fixture, product string) (GameView, string) {
	t.Helper()
	vendor := fmt.Sprintf("SaveHubTest%d", time.Now().UnixNano())
	key := `Software\` + vendor + `\` + product
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, key)
		_ = registry.DeleteKey(registry.CURRENT_USER, `Software\`+vendor)
	})
	for name, value := range map[string]uint32{
		"Screenmanager Resolution Width_h182942802": 1920,
		"HP_h5862365": 42,
	} {
		if err := k.SetDWordValue(name, value); err != nil {
			k.Close()
			t.Fatal(err)
		}
	}
	if err := k.SetBinaryValue("NextScene_h366211292", []byte("Scene02\x00")); err != nil {
		k.Close()
		t.Fatal(err)
	}
	if err := k.SetStringValue("Greeting_h111", "hello"); err != nil {
		k.Close()
		t.Fatal(err)
	}
	if err := k.SetQWordValue("Big_h222", 123456789); err != nil {
		k.Close()
		t.Fatal(err)
	}
	k.Close()

	// LocalLow 里只有日志：存档全部在注册表。
	local := filepath.Join(f.roots.LocalLow, vendor, product)
	f.write(filepath.Join(local, "output_log.txt"), "log")

	g, err := f.svc.store.AddGame(store.Game{
		Name:        product,
		Path:        local,
		Source:      store.SourceAuto,
		Trusted:     true,
		Kind:        "unity",
		RegistryKey: key,
		Slots:       store.DefaultSlots(),
		Snapshots:   []store.Snapshot{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return f.get(g.ID), key
}

// prefsInDir 读一份快照目录里的 playerprefs.json。
func prefsInDir(t *testing.T, dir string) []unityprefs.Value {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, unityprefs.SnapshotFileName))
	if err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Values []unityprefs.Value `json:"values"`
	}
	if err := json.Unmarshal(data, &snap); err != nil {
		t.Fatal(err)
	}
	return snap.Values
}

// readPrefs 把此刻注册表里的值导出来，用来和快照逐字节比较。
func readPrefs(t *testing.T, key string) []unityprefs.Value {
	t.Helper()
	dir := t.TempDir()
	if err := unityprefs.WriteSnapshot(key, dir); err != nil {
		t.Fatal(err)
	}
	return prefsInDir(t, dir)
}

func TestRegistrySaveBackupAndRestore(t *testing.T) {
	f := newFixture(t)
	g, key := newRegistryGame(t, f, "URJJ")
	if g.RegistryKey != key || g.Kind != "unity" || !g.Trusted {
		t.Fatalf("registry game view = %+v", g)
	}
	if !g.Present || g.LocalFiles != 5 || g.LocalSize == 0 || g.LocalTime == "" {
		t.Errorf("local registry stats = present %v, files %d, size %d, time %q", g.Present, g.LocalFiles, g.LocalSize, g.LocalTime)
	}
	before := readPrefs(t, key)
	if len(before) != 5 {
		t.Fatalf("read %d registry values, want 5: %+v", len(before), before)
	}

	first, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != StatusSaved || first.SnapshotID == "" {
		t.Fatalf("first sync = %+v", first)
	}
	snapDir := f.snapDir(first.SnapshotID)
	if got := prefsInDir(t, snapDir); !reflect.DeepEqual(got, before) {
		t.Errorf("the snapshot should hold every registry value unchanged:\n got %+v\nwant %+v", got, before)
	}

	// 又玩了一阵：改了一个值、删了一个值、多了一个值。
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.SetDWordValue("HP_h5862365", 7); err != nil {
		t.Fatal(err)
	}
	if err := k.DeleteValue("NextScene_h366211292"); err != nil {
		t.Fatal(err)
	}
	if err := k.SetDWordValue("Visited_h999", 1); err != nil {
		t.Fatal(err)
	}
	k.Close()
	played := readPrefs(t, key)

	second, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if second.SnapshotID == first.SnapshotID {
		t.Fatal("syncing after the registry changed should create a new snapshot")
	}

	// 恢复到第一份：注册表整套变回当初的样子，多出来的值也删掉。
	res, err := f.svc.Restore(g.ID, first.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	if res.KeptID == "" {
		t.Fatal("restoring over an existing registry save must keep the current one first")
	}
	if got := readPrefs(t, key); !reflect.DeepEqual(got, before) {
		t.Errorf("registry after restore:\n got %+v\nwant %+v", got, before)
	}
	if got := prefsInDir(t, f.snapDir(res.KeptID)); !reflect.DeepEqual(got, played) {
		t.Errorf("the kept copy should hold the registry as it was right before restoring:\n got %+v\nwant %+v", got, played)
	}

	// 注册表存档不支持单文件/单存档位恢复。
	if _, err := f.svc.RestoreFiles(g.ID, first.SnapshotID, []string{unityprefs.SnapshotFileName}); err == nil || !strings.Contains(err.Error(), "整套恢复") {
		t.Errorf("RestoreFiles on a registry save = %v, want a whole-set error", err)
	}
}

func TestRegistrySaveRestoreRebuildsMissingKeyAndRefusesWhileRunning(t *testing.T) {
	f := newFixture(t)
	g, key := newRegistryGame(t, f, "URJJ")
	before := readPrefs(t, key)
	first, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}

	// 注册表键没了：同步报不存在，恢复则从备份重新建键。
	if err := registry.DeleteKey(registry.CURRENT_USER, key); err != nil {
		t.Fatal(err)
	}
	if gone := f.get(g.ID); gone.Present {
		t.Error("the view should report the registry save as missing")
	}
	if _, err := f.svc.SyncBackup(g.ID); err == nil || !strings.Contains(err.Error(), "注册表存档不存在") {
		t.Errorf("sync with a missing registry key = %v, want a clear error", err)
	}
	res, err := f.svc.Restore(g.ID, first.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	if res.KeptID != "" {
		t.Errorf("nothing was there to keep, but KeptID = %q", res.KeptID)
	}
	if got := readPrefs(t, key); !reflect.DeepEqual(got, before) {
		t.Errorf("registry rebuilt from snapshot:\n got %+v\nwant %+v", got, before)
	}

	// 游戏在运行时拦住恢复，注册表保持原样。
	if err := f.svc.SetExeNames(g.ID, "uraroji.exe"); err != nil {
		t.Fatal(err)
	}
	f.svc.loadProcs = func() (procTable, error) { return fakeProcs{"uraroji.exe": true}, nil }
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.SetDWordValue("HP_h5862365", 99); err != nil {
		t.Fatal(err)
	}
	k.Close()
	played := readPrefs(t, key)
	if _, err := f.svc.Restore(g.ID, first.SnapshotID); !errors.Is(err, ErrGameRunning) {
		t.Fatalf("restore while the game is running = %v, want ErrGameRunning", err)
	}
	if got := readPrefs(t, key); !reflect.DeepEqual(got, played) {
		t.Errorf("registry was touched although the game is running:\n got %+v\nwant %+v", got, played)
	}
}

func TestPurgeRegistryGameDeletesKeyLocalLogsAndSnapshots(t *testing.T) {
	f := newFixture(t)
	g, key := newRegistryGame(t, f, "URJJ")
	backup, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	owner := f.owner(backup.SnapshotID) // 游戏清掉之后就查不到它的文件夹了，先记下

	res, err := f.svc.PurgeGame(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !res.RemovedRegistry {
		t.Error("RemovedRegistry should be true")
	}
	if res.RemovedSnapshots != 1 {
		t.Errorf("RemovedSnapshots = %d, want 1", res.RemovedSnapshots)
	}
	if len(res.DeletedDirs) != 1 || res.DeletedDirs[0] != g.Path {
		t.Errorf("DeletedDirs = %v, want [%s]", res.DeletedDirs, g.Path)
	}
	if _, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE); !errors.Is(err, registry.ErrNotExist) {
		t.Errorf("the registry save key should be gone, open err = %v", err)
	}
	for _, p := range []string{g.Path, filepath.Dir(g.Path), f.svc.store.SnapshotDir(owner, backup.SnapshotID)} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s should be deleted, stat err = %v", p, err)
		}
	}
	if games, _ := f.svc.ListGames(); len(games) != 0 {
		t.Errorf("the game should be removed from the library: %+v", games)
	}
}
