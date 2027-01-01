package store

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CrazyStudent13/save-hub/internal/archive"
)

// legacySnapshotDoc 造一份旧版（索引版本 2）的索引和侧车元数据，快照是一个 zip 包。
func writeLegacyLibrary(t *testing.T, root, snapshotID, zipHash string, size int64, fileCount int) {
	t.Helper()
	slots := make([]map[string]any, 0, defaultSlots)
	for i := 1; i <= defaultSlots; i++ {
		slots = append(slots, map[string]any{"id": fmt.Sprintf("s%d", i), "name": fmt.Sprintf("存档 %d", i)})
	}
	snap := map[string]any{
		"id":          snapshotID,
		"gameId":      "g1",
		"slotId":      "s1",
		"origin":      OriginBackup,
		"createdAt":   time.Date(2026, 12, 26, 21, 52, 0, 0, time.Local).Format(time.RFC3339),
		"size":        size,
		"archiveSize": 123, // 旧版才有，迁移后应该没了
		"fileCount":   fileCount,
		"hash":        zipHash,
		"note":        "",
	}
	game := map[string]any{
		"id": "g1", "name": "Lucky", "path": filepath.Join("games", "lucky"), "source": SourceManual,
		"trusted": true, "kind": "", "exeNames": []string{}, "installDir": "", "steamAppId": "",
		"categories": []string{}, "slots": slots, "snapshots": []map[string]any{snap},
	}
	index := map[string]any{
		"version":    2,
		"games":      []map[string]any{game},
		"categories": []string{},
		"ignored":    []string{},
	}
	data, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(IndexPath(root), data, 0o644); err != nil {
		t.Fatal(err)
	}
	sidecar := map[string]any{
		"game":     map[string]any{"id": "g1", "name": "Lucky"},
		"slot":     map[string]any{"id": "s1", "name": "存档 1"},
		"savePath": filepath.Join("games", "lucky"),
		"snapshot": snap,
	}
	meta, err := json.MarshalIndent(sidecar, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "snapshots"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "snapshots", snapshotID+".json"), meta, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeLegacyZip(t *testing.T, root, snapshotID string, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "snapshots"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "snapshots", snapshotID+".zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func mustHashFile(t *testing.T, p string) string {
	t.Helper()
	hash, err := archive.FileHash(p)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestOpenMigratesLegacyZipSnapshots(t *testing.T) {
	root := t.TempDir()
	zipPath := writeLegacyZip(t, root, "snap1", map[string]string{"slot1.dat": "v1", "sub/config.ini": "[a]"})
	writeLegacyLibrary(t, root, "snap1", mustHashFile(t, zipPath), 5, 2)

	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	lib := s.Library()
	if lib.Version != libraryVersion {
		t.Errorf("version = %d, want %d", lib.Version, libraryVersion)
	}
	g, ok := lib.Find("g1")
	if !ok {
		t.Fatal("game g1 is missing")
	}
	snap, ok := g.Snapshot("snap1")
	if !ok {
		t.Fatal("snapshot snap1 is missing")
	}
	stats, err := archive.InspectDir(s.SnapshotDir(g, "snap1"))
	if err != nil {
		t.Fatal(err)
	}
	if snap.Hash != stats.Hash || snap.Size != stats.Size || snap.FileCount != stats.FileCount {
		t.Errorf("snapshot = %+v, want content stats %+v", snap, stats)
	}
	if data, err := os.ReadFile(filepath.Join(s.SnapshotDir(g, "snap1"), "slot1.dat")); err != nil || string(data) != "v1" {
		t.Errorf("migrated folder holds %q, err %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(s.SnapshotDir(g, "snap1"), "sub", "config.ini")); err != nil || string(data) != "[a]" {
		t.Errorf("migrated sub file holds %q, err %v", data, err)
	}
	if _, err := os.Stat(zipPath); !os.IsNotExist(err) {
		t.Errorf("the old zip should be gone after the index is written, stat err = %v", err)
	}

	// 侧车元数据跟着换成新哈希，旧版的 archiveSize 不再出现。
	data, err := os.ReadFile(MetaPath(root, g, "snap1"))
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	if err := json.Unmarshal(data, &meta); err != nil {
		t.Fatal(err)
	}
	doc, ok := meta["snapshot"].(map[string]any)
	if !ok {
		t.Fatalf("sidecar has no snapshot object: %s", data)
	}
	if doc["hash"] != stats.Hash {
		t.Errorf("sidecar hash = %v, want %s", doc["hash"], stats.Hash)
	}
	if _, has := doc["archiveSize"]; has {
		t.Error("sidecar still has archiveSize")
	}

	// 索引本身也落盘成新版本。
	onDisk, err := os.ReadFile(IndexPath(root))
	if err != nil {
		t.Fatal(err)
	}
	var version struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(onDisk, &version); err != nil {
		t.Fatal(err)
	}
	if version.Version != libraryVersion {
		t.Errorf("index on disk version = %d, want %d", version.Version, libraryVersion)
	}
	for _, e := range mustReadDir(t, filepath.Join(root, "snapshots")) {
		if strings.HasPrefix(e.Name(), "tmp-") {
			t.Errorf("leftover temp dir %s", e.Name())
		}
	}

	// 再打开一次：哈希不变，不会重复迁移。
	again, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	g2, _ := again.Library().Find("g1")
	snap2, _ := g2.Snapshot("snap1")
	if snap2.Hash != stats.Hash {
		t.Errorf("hash after reopening = %q, want %q", snap2.Hash, stats.Hash)
	}
}

func TestOpenKeepsAnUnreadableLegacyZip(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "snapshots"), 0o755); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(root, "snapshots", "snap1.zip")
	if err := os.WriteFile(zipPath, []byte("not a zip any more"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash := mustHashFile(t, zipPath) // 故意让旧索引的哈希对得上，看解不开时会不会乱删
	writeLegacyLibrary(t, root, "snap1", hash, 5, 2)

	s, err := Open(root)
	if err != nil {
		t.Fatalf("a broken old backup must not stop the app from opening: %v", err)
	}
	g, _ := s.Library().Find("g1")
	if _, err := os.Stat(s.SnapshotDir(g, "snap1")); !os.IsNotExist(err) {
		t.Errorf("a broken zip must not produce a snapshot folder, stat err = %v", err)
	}
	if _, err := os.Stat(zipPath); err != nil {
		t.Errorf("the old zip must be kept when it cannot be read: %v", err)
	}
	snap, _ := g.Snapshot("snap1")
	if snap.Hash != hash {
		t.Errorf("the broken snapshot's hash changed to %q", snap.Hash)
	}
}

// 上次迁移已经把 zip 解成文件夹，但索引还没写就中断了：再打开要把哈希补上，旧 zip 清掉。
func TestOpenRecoversAfterExtractBeforeIndexWrite(t *testing.T) {
	root := t.TempDir()
	zipPath := writeLegacyZip(t, root, "snap1", map[string]string{"slot1.dat": "v1", "sub/config.ini": "[a]"})
	zipHash := mustHashFile(t, zipPath)
	writeLegacyLibrary(t, root, "snap1", zipHash, 5, 2)
	// 模拟上次只完成到解压：文件夹已经在，索引里还是旧哈希。
	if err := os.MkdirAll(filepath.Join(root, "snapshots", "snap1", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range map[string]string{"slot1.dat": "v1", "sub/config.ini": "[a]"} {
		if err := os.WriteFile(filepath.Join(root, "snapshots", "snap1", filepath.FromSlash(rel)), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	g, _ := s.Library().Find("g1")
	snap, _ := g.Snapshot("snap1")
	stats, err := archive.InspectDir(s.SnapshotDir(g, "snap1"))
	if err != nil {
		t.Fatal(err)
	}
	if snap.Hash != stats.Hash {
		t.Errorf("hash = %q, want the content hash %q", snap.Hash, stats.Hash)
	}
	if _, err := os.Stat(zipPath); !os.IsNotExist(err) {
		t.Errorf("the leftover old zip should be deleted now, stat err = %v", err)
	}
}

// 旧版（索引版本 3）的库：界面摆很多存档位。打开时每款游戏只留一个装当前备份的存档位，
// 其他放过备份的存档位转成留底，空存档位和用不上的名字都去掉。
func TestOpenCollapsesSlotsToCurrentAndKept(t *testing.T) {
	root := t.TempDir()
	snapsDir := filepath.Join(root, "snapshots")
	writeSnap := func(id string, files map[string]string) Snapshot {
		dir := filepath.Join(snapsDir, id)
		for rel, content := range files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		stats, err := archive.InspectDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		return Snapshot{ID: id, Size: stats.Size, FileCount: stats.FileCount, Hash: stats.Hash}
	}
	older := time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local)
	newer := time.Date(2026, 12, 26, 10, 0, 0, 0, time.Local)
	oldSnap := writeSnap("snapA", map[string]string{"a.dat": "old"})
	oldSnap.SlotID, oldSnap.Origin, oldSnap.CreatedAt = "s1", OriginBackup, older
	newSnap := writeSnap("snapB", map[string]string{"a.dat": "new", "b.dat": "b"})
	newSnap.SlotID, newSnap.Origin, newSnap.CreatedAt = "s2", OriginBackup, newer
	keptSnap := writeSnap("snapK", map[string]string{"k.dat": "k"})
	keptSnap.Origin, keptSnap.CreatedAt = OriginPreRestore, older.Add(time.Hour)

	lib := Library{
		Version: 3,
		Games: []Game{
			{
				ID: "g1", Name: "Old", Path: filepath.Join("games", "old"), Source: SourceManual,
				Slots:     []Slot{{ID: "s1", Name: "存档 1"}, {ID: "s2", Name: "通宵前"}, {ID: "s3", Name: "存档 3"}},
				Snapshots: []Snapshot{oldSnap, newSnap, keptSnap},
			},
			{
				ID: "g2", Name: "Empty", Path: filepath.Join("games", "empty"), Source: SourceManual,
				Slots: []Slot{{ID: "e1", Name: "存档 1"}, {ID: "e2", Name: "存档 2"}},
			},
		},
	}
	data, err := json.MarshalIndent(lib, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(IndexPath(root), data, 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if v := s.Library().Version; v != libraryVersion {
		t.Errorf("version = %d, want %d", v, libraryVersion)
	}
	g, ok := s.Library().Find("g1")
	if !ok {
		t.Fatal("game g1 is missing")
	}
	// 最新的一份备份（s2）留下当当前备份，其他存档位里的备份转成留底；没放东西的 s3 去掉。
	if len(g.Slots) != 1 || g.Slots[0].ID != "s2" {
		t.Errorf("slots = %+v, want just s2", g.Slots)
	}
	if snap, ok := g.Snapshot("snapB"); !ok || snap.SlotID != "s2" || snap.Origin != OriginBackup {
		t.Errorf("current snapshot = %+v ok=%v, want snapB in s2", snap, ok)
	}
	if snap, ok := g.Snapshot("snapA"); !ok || snap.SlotID != "" || snap.Origin != OriginReplaced {
		t.Errorf("older backup = %+v ok=%v, want it moved to kept", snap, ok)
	}
	if snap, ok := g.Snapshot("snapK"); !ok || snap.SlotID != "" || snap.Origin != OriginPreRestore {
		t.Errorf("kept snapshot = %+v ok=%v, want it untouched", snap, ok)
	}
	// 没有备份的游戏只留一个空存档位。
	g2, _ := s.Library().Find("g2")
	if len(g2.Slots) != 1 || len(g2.Snapshots) != 0 {
		t.Errorf("g2 = %+v, want one empty slot and no snapshots", g2)
	}
	// 文档文件都还在，没有被迁移删掉。
	for _, id := range []string{"snapA", "snapB", "snapK"} {
		if _, err := os.Stat(s.SnapshotDir(g, id)); err != nil {
			t.Errorf("snapshot %s disappeared: %v", id, err)
		}
	}
	// 索引落盘成新版本，侧车里的存档位信息也跟着变。
	raw, err := os.ReadFile(IndexPath(root))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk.Version != libraryVersion {
		t.Errorf("index on disk version = %d, want %d", onDisk.Version, libraryVersion)
	}
	sidecarData, err := os.ReadFile(MetaPath(root, g, "snapA")) // 迁完侧车在游戏文件夹里
	if err != nil {
		t.Fatal(err)
	}
	var sidecar map[string]any
	if err := json.Unmarshal(sidecarData, &sidecar); err != nil {
		t.Fatal(err)
	}
	if sidecar["slot"] != nil {
		t.Errorf("sidecar slot = %v, want null for a kept snapshot", sidecar["slot"])
	}
	snapDoc, _ := sidecar["snapshot"].(map[string]any)
	if snapDoc["slotId"] != "" || snapDoc["origin"] != OriginReplaced {
		t.Errorf("sidecar snapshot = %v, want it moved to kept", snapDoc)
	}
}

// 旧版（索引版本 4）的库：游戏已经带 launchExe。打开时升到当前版本，数据原样保留，
// 快照侧车不用重写，旧内容也不搬。
func TestOpenUpgradesV4KeepsLaunchExe(t *testing.T) {
	root := t.TempDir()
	lib := Library{
		Version:    4,
		Categories: []string{"RPG"},
		Games: []Game{{
			ID: "g1", Name: "Newer Old", Path: filepath.Join("games", "newer-old"), Source: SourceManual,
			LaunchExe: "Game.exe",
			Slots:     []Slot{{ID: "s1", Name: "存档 1"}},
		}},
	}
	data, err := json.MarshalIndent(lib, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(IndexPath(root), data, 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if v := s.Library().Version; v != libraryVersion {
		t.Errorf("version = %d, want %d", v, libraryVersion)
	}
	g, ok := s.Library().Find("g1")
	if !ok {
		t.Fatal("game g1 is missing")
	}
	if g.LaunchExe != "Game.exe" {
		t.Errorf("LaunchExe = %q, want it kept", g.LaunchExe)
	}
	if g.Name != "Newer Old" || len(s.Library().Categories) != 1 || s.Library().Categories[0] != "RPG" {
		t.Errorf("library = %+v, want old content kept as it was", s.Library())
	}

	// 磁盘上的索引也写成了当前版本，launchExe 还在。
	raw, err := os.ReadFile(IndexPath(root))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk struct {
		Version int `json:"version"`
		Games   []struct {
			LaunchExe string `json:"launchExe"`
		} `json:"games"`
	}
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk.Version != libraryVersion {
		t.Errorf("index on disk version = %d, want %d", onDisk.Version, libraryVersion)
	}
	if len(onDisk.Games) != 1 || onDisk.Games[0].LaunchExe != "Game.exe" {
		t.Errorf("games on disk = %+v, want launchExe kept", onDisk.Games)
	}
}

func mustReadDir(t *testing.T, dir string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}
