package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/steamstore"
	"github.com/CrazyStudent13/save-hub/internal/store"
	"github.com/CrazyStudent13/save-hub/internal/summary"
	"github.com/CrazyStudent13/save-hub/internal/trash"
)

// fakeBin 是测试里的回收站：记下放进来的目录，然后照常删掉。真的回收站有自己的测试（internal/trash），
// 这里不碰它，免得每跑一次测试就往回收站里丢东西。
type fakeBin struct {
	dirs        []string // 放进来的目录，按先后
	unavailable bool     // 模拟「这个盘没有回收站」
}

func (b *fakeBin) Available(path string) error {
	if b.unavailable {
		return fmt.Errorf("%w（%s 这个盘）", trash.ErrUnavailable, filepath.VolumeName(path)+`\`)
	}
	return nil
}

func (b *fakeBin) Recycle(path string) error {
	if err := b.Available(path); err != nil {
		return err
	}
	b.dirs = append(b.dirs, path)
	return os.RemoveAll(path)
}

// fakeProcs 是进程表的桩：里面是「正在运行」的进程名。
// 桩里没有路径的概念：给了的进程名按名字算；安装目录里翻到的也按名字算，等价于路径拿不到。
// 通用名字的挑剔在真的 gameproc 里，那里有自己的测试。
type fakeProcs map[string]bool

func (f fakeProcs) Running(exeNames, installExes []string, _ string) []string {
	var hits []string
	for _, n := range slices.Concat(exeNames, installExes) {
		n = strings.ToLower(strings.TrimSpace(n))
		if n != "" && f[n] && !slices.Contains(hits, n) {
			hits = append(hits, n)
		}
	}
	slices.Sort(hits)
	return hits
}

type fixture struct {
	t     *testing.T
	svc   *Service
	home  string
	roots scan.Roots
	env   Env
	bin   *fakeBin
}

// newFixture 在临时目录里搭一套假的系统目录和一个空的存储，设置文件也在临时目录里；
// 进程表和文件占用都是「什么都没在运行」，回收站是只记录的桩。
func newFixture(t *testing.T) fixture {
	t.Helper()
	home := t.TempDir()
	roots := scan.Roots{
		Home:          home,
		LocalLow:      filepath.Join(home, "LocalLow"),
		Roaming:       filepath.Join(home, "Roaming"),
		Local:         filepath.Join(home, "Local"),
		Documents:     filepath.Join(home, "Documents"),
		SavedGames:    filepath.Join(home, "Saved Games"),
		Steam:         filepath.Join(home, "Steam"),
		EpicManifests: filepath.Join(home, "EpicManifests"),
	}
	st, err := store.Open(filepath.Join(home, "savehub-data"))
	if err != nil {
		t.Fatal(err)
	}
	env := Env{
		SettingsPath:     filepath.Join(home, "config", "settings.json"),
		SettingsWritable: true,
		DefaultDataDir:   filepath.Join(home, "savehub-data"),
	}
	svc := New(st, roots, env)
	svc.loadProcs = func() (procTable, error) { return fakeProcs{}, nil }
	svc.locked = func([]string) []string { return nil }
	svc.guessDirs = func() []scan.DirGuess { return nil }
	svc.steamMeta = func([]int) map[int]steamstore.Meta { return nil }
	bin := &fakeBin{}
	svc.recycleBin = bin
	return fixture{t: t, svc: svc, home: home, roots: roots, env: env, bin: bin}
}

func (f fixture) write(path, content string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) read(path string) string {
	f.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// tree 列出 root 下全部文件的相对路径。
func tree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	slices.Sort(out)
	return out
}

// newSaveDir 造一个存档目录，里面一份存档。
func (f fixture) newSaveDir(name, content string) string {
	f.t.Helper()
	dir := filepath.Join(f.home, "saves", name)
	f.write(filepath.Join(dir, "slot1.dat"), content)
	return dir
}

// twoSlotSave 造一个有两个存档文件的存档目录，像一个游戏里有两个存档位。
func (f fixture) twoSlotSave(content string) string {
	f.t.Helper()
	dir := filepath.Join(f.home, "saves", "Knight")
	f.write(filepath.Join(dir, "slot1.dat"), content)
	f.write(filepath.Join(dir, "slot2.dat"), content)
	return dir
}

func modTime(t *testing.T, p string) time.Time {
	t.Helper()
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

// newUnityGame 造一款带 Player.log 的 Unity 游戏并靠嗅探把它收进库。
func (f fixture) newUnityGame(name, content string) GameView {
	f.t.Helper()
	dir := filepath.Join(f.roots.LocalLow, "Studio", name)
	f.write(filepath.Join(dir, "slot1.dat"), content)
	f.write(filepath.Join(dir, "Player.log"), "log")
	res, err := f.svc.Refresh()
	if err != nil || res.Added != 1 {
		f.t.Fatalf("refresh: added %d, err %v", res.Added, err)
	}
	return f.byName(name)
}

// byName 从列表里按名字取一款游戏的视图。
func (f fixture) byName(name string) GameView {
	f.t.Helper()
	games, err := f.svc.ListGames()
	if err != nil {
		f.t.Fatal(err)
	}
	for _, g := range games {
		if g.Name == name {
			return g
		}
	}
	f.t.Fatalf("game %q is not listed", name)
	return GameView{}
}

func (f fixture) add(saveDir string) GameView {
	f.t.Helper()
	g, err := f.svc.AddGame(saveDir)
	if err != nil {
		f.t.Fatal(err)
	}
	return g
}

func (f fixture) backup(g GameView) BackupResult {
	f.t.Helper()
	res, err := f.svc.Backup(g.ID, g.Slots[0].ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

func (f fixture) get(gameID string) GameView {
	f.t.Helper()
	games, err := f.svc.ListGames()
	if err != nil {
		f.t.Fatal(err)
	}
	for _, g := range games {
		if g.ID == gameID {
			return g
		}
	}
	f.t.Fatalf("game %s is not listed", gameID)
	return GameView{}
}

// owner 找到存着某份快照的游戏在库里的记录。快照放在游戏自己的文件夹下面，找位置要靠它。
func (f fixture) owner(snapshotID string) store.Game {
	f.t.Helper()
	for _, g := range f.svc.store.Library().Games {
		if _, ok := g.Snapshot(snapshotID); ok {
			return g
		}
	}
	f.t.Fatalf("snapshot %s does not belong to any game in the library", snapshotID)
	return store.Game{}
}

// snapDir 返回一份快照在磁盘上的目录。
func (f fixture) snapDir(snapshotID string) string {
	f.t.Helper()
	return f.svc.store.SnapshotDir(f.owner(snapshotID), snapshotID)
}

// snapshotContent 读出一份快照目录里每个文件的内容。
func (f fixture) snapshotContent(id string) map[string]string {
	f.t.Helper()
	root := f.snapDir(id)
	out := map[string]string{}
	for _, rel := range tree(f.t, root) {
		out[rel] = f.read(filepath.Join(root, filepath.FromSlash(rel)))
	}
	return out
}

// neighbours 返回存档目录旁边还有哪些东西，正常情况下只有存档目录自己。
func neighbours(save string) []string {
	entries, _ := os.ReadDir(filepath.Dir(save))
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestBackupThenRestoreRoundTrip(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "first playthrough")
	g := f.add(save)

	backup := f.backup(g)
	if backup.Status != StatusSaved || backup.SnapshotID == "" {
		t.Fatalf("backup = %+v, want saved", backup)
	}
	if got := f.snapshotContent(backup.SnapshotID); got["slot1.dat"] != "first playthrough" {
		t.Errorf("the archive holds %v", got)
	}

	// 本地往下玩了：改了存档，还多了一个备份时没有的文件。
	f.write(filepath.Join(save, "slot1.dat"), "second playthrough")
	f.write(filepath.Join(save, "extra.dat"), "added later")

	res, err := f.svc.Restore(g.ID, backup.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	if res.KeptID == "" {
		t.Fatal("restore must always keep a copy of the current save first")
	}
	after := f.get(g.ID)
	kept := f.snapshot(after, res.KeptID)
	if kept.SlotID != "" || kept.Origin != store.OriginPreRestore {
		t.Errorf("the pre-restore copy should sit outside the slots with origin pre-restore, got %+v", kept)
	}
	if got := f.snapshotContent(res.KeptID); got["slot1.dat"] != "second playthrough" || got["extra.dat"] != "added later" {
		t.Errorf("the kept copy should hold the save as it was right before restoring, got %v", got)
	}

	// 本地变回快照时的样子：后来多出来的文件也没了。
	if got := tree(t, save); !slices.Equal(got, []string{"slot1.dat"}) {
		t.Errorf("local files after restore = %v, want only slot1.dat", got)
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "first playthrough" {
		t.Errorf("local save after restore = %q", got)
	}
	if got := neighbours(save); len(got) != 1 {
		t.Errorf("the temporary dirs used for swapping should be gone, found %v", got)
	}
}

// snapshot 在游戏的快照列表里按 ID 找。
func (f fixture) snapshot(g GameView, id string) SnapshotView {
	f.t.Helper()
	for _, s := range g.Snapshots {
		if s.ID == id {
			return s
		}
	}
	f.t.Fatalf("snapshot %s not found on %s", id, g.Name)
	return SnapshotView{}
}

func TestRestoreRefusesWhileGameIsRunning(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")

	if err := f.svc.SetExeNames(g.ID, "Knight"); err != nil {
		t.Fatal(err)
	}
	f.svc.loadProcs = func() (procTable, error) { return fakeProcs{"knight.exe": true}, nil }

	_, err := f.svc.Restore(g.ID, backup.SnapshotID)
	if !errors.Is(err, ErrGameRunning) {
		t.Fatalf("err = %v, want ErrGameRunning", err)
	}
	if !strings.Contains(err.Error(), "knight.exe") {
		t.Errorf("the message should name the process so the user knows what to close: %v", err)
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v2" {
		t.Errorf("local save was touched although the game is running: %q", got)
	}
	if got := f.get(g.ID).Running; !slices.Equal(got, []string{"knight.exe"}) {
		t.Errorf("Running = %v, want [knight.exe]", got)
	}
}

func TestRestoreTreatsLockedUnityLogAsRunning(t *testing.T) {
	f := newFixture(t)
	g := f.newUnityGame("Knight", "v1")
	save := g.Path
	if g.Kind != "unity" {
		t.Fatalf("the game should have been recognised as Unity, got %+v", g)
	}
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	f.svc.locked = func(files []string) []string {
		for _, file := range files {
			if filepath.Base(file) == "Player.log" {
				return files
			}
		}
		return nil
	}

	_, err := f.svc.Restore(g.ID, backup.SnapshotID)
	if !errors.Is(err, ErrGameRunning) {
		t.Fatalf("err = %v, want ErrGameRunning", err)
	}
	if !strings.Contains(err.Error(), "Player.log") {
		t.Errorf("message should mention Player.log: %v", err)
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v2" {
		t.Errorf("local save was touched: %q", got)
	}
}

func TestRestoreAbortsWhenItCannotKeepTheCurrentSave(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	// 一个超过单份上限的大文件：留底必然失败。
	big := filepath.Join(save, "huge.cache")
	f.write(big, "")
	if err := os.Truncate(big, MaxSourceBytes+1); err != nil {
		t.Fatal(err)
	}

	_, err := f.svc.Restore(g.ID, backup.SnapshotID)
	if err == nil {
		t.Fatal("restore must not go ahead when the current save cannot be kept")
	}
	if !strings.Contains(err.Error(), "留底") || !strings.Contains(err.Error(), "没有改动") {
		t.Errorf("message should say the keep step failed and nothing was changed: %v", err)
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v2" {
		t.Errorf("local save was touched: %q", got)
	}
	if _, err := os.Stat(big); err != nil {
		t.Errorf("the big file disappeared: %v", err)
	}
	if got := f.get(g.ID).Snapshots; len(got) != 1 {
		t.Errorf("snapshots = %d, want just the original backup", len(got))
	}
}

// failRename 让 when 认可的那一次目录改名失败，其余照常。用来模拟换入过程的每一步出错。
func (f fixture) failRename(when func(oldpath, newpath string) bool) {
	f.t.Helper()
	orig := f.svc.rename
	f.svc.rename = func(oldpath, newpath string) error {
		if when(filepath.Clean(oldpath), filepath.Clean(newpath)) {
			return errors.New("simulated failure")
		}
		return orig(oldpath, newpath)
	}
}

// 这些是换入存档目录时会发生的几次改名，target 是存档目录本身。
func movesAside(target string) func(oldpath, newpath string) bool {
	return func(oldpath, _ string) bool { return oldpath == filepath.Clean(target) }
}

func movesIn(target string) func(_, newpath string) bool {
	return func(_, newpath string) bool { return newpath == filepath.Clean(target) }
}

func TestRestoreLeavesLocalSaveAloneWhenItCannotBeMoved(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	// 目标目录挪不开，比如有程序开着里面的文件。
	f.failRename(movesAside(save))

	_, err := f.svc.Restore(g.ID, backup.SnapshotID)
	if err == nil || !strings.Contains(err.Error(), "没有改动") {
		t.Fatalf("err = %v, want an aborted restore", err)
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v2" {
		t.Errorf("local save was touched: %q", got)
	}
	if got := neighbours(save); len(got) != 1 {
		t.Errorf("the half-extracted staging dir should be cleaned up, found %v", got)
	}
}

func TestRestoreRollsBackWhenTheNewSaveCannotBeMovedIn(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	// 新目录顶不上去。
	f.failRename(func(oldpath, _ string) bool { return strings.HasSuffix(oldpath, stagingSuffix) })

	_, err := f.svc.Restore(g.ID, backup.SnapshotID)
	if err == nil || !strings.Contains(err.Error(), "回滚") {
		t.Fatalf("err = %v, want a rolled-back restore", err)
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v2" {
		t.Errorf("after rollback the local save should be the one from before restoring, got %q", got)
	}
	if got := neighbours(save); len(got) != 1 {
		t.Errorf("neither the staging dir nor the moved-aside dir may stay behind, found %v", got)
	}
}

func TestRestoreReportsWhenEvenTheRollbackFails(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	// 原目录挪得开，但新目录顶不上去、原目录也挪不回来：凡是挪回存档目录的改名都失败。
	f.failRename(movesIn(save))

	_, err := f.svc.Restore(g.ID, backup.SnapshotID)
	if err == nil || !strings.Contains(err.Error(), "没能挪回去") {
		t.Fatalf("err = %v, want a message that says the rollback failed", err)
	}
	if !strings.Contains(err.Error(), oldSuffix) {
		t.Errorf("the message should tell where the original save dir sits now: %v", err)
	}
	// 这是最坏的情况，但存档一份都没丢：原目录还在旁边，留底里也有一份。
	if got := f.read(filepath.Join(save+oldSuffix, "slot1.dat")); got != "v2" {
		t.Errorf("the original save dir should still sit next to the target, got %q", got)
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

func TestRestoreRefusesBrokenSnapshot(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	dir := f.snapDir(backup.SnapshotID)

	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Restore(g.ID, backup.SnapshotID); err == nil || !strings.Contains(err.Error(), "不见了") {
		t.Errorf("missing snapshot: err = %v", err)
	}
	if !f.get(g.ID).Snapshots[0].Missing {
		t.Error("the snapshot should be flagged as missing")
	}

	// 目录还在，但里面的文件被改过：内容和记录的校验值对不上。
	f.write(filepath.Join(dir, "slot1.dat"), "tampered")
	if _, err := f.svc.Restore(g.ID, backup.SnapshotID); err == nil || !strings.Contains(err.Error(), "校验值") {
		t.Errorf("tampered snapshot: err = %v", err)
	}

	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v2" {
		t.Errorf("local save was touched: %q", got)
	}
}

func TestRestoreRecreatesMissingSaveDir(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)
	backup := f.backup(g)
	if err := os.RemoveAll(save); err != nil {
		t.Fatal(err)
	}
	if f.get(g.ID).Present {
		t.Fatal("a game whose save dir is gone should not be Present")
	}

	res, err := f.svc.Restore(g.ID, backup.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	if res.KeptID != "" {
		t.Errorf("there was nothing to keep, got KeptID %q", res.KeptID)
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v1" {
		t.Errorf("local save after restore = %q", got)
	}
}

// ---- 单独恢复 ----

// 列出一份备份里的文件：名字、大小、修改时间。子目录里的用斜杠隔着。
func TestSnapshotFilesListsWhatIsInside(t *testing.T) {
	f := newFixture(t)
	save := f.twoSlotSave("v1")
	f.write(filepath.Join(save, "sub", "config.ini"), "[a]")
	stamp := time.Date(2024, 9, 23, 2, 4, 6, 0, time.Local)
	if err := os.Chtimes(filepath.Join(save, "slot1.dat"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	g := f.add(save)
	backup := f.backup(g)

	files, err := f.svc.SnapshotFiles(g.ID, backup.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, file := range files {
		names = append(names, file.Name)
	}
	if !slices.Equal(names, []string{"slot1.dat", "slot2.dat", "sub/config.ini"}) {
		t.Fatalf("files = %v", names)
	}
	if files[0].Size != 2 || files[2].Size != 3 {
		t.Errorf("sizes = %d and %d, want 2 and 3", files[0].Size, files[2].Size)
	}
	if files[0].Modified != "2024-09-23 02:04" {
		t.Errorf("slot1.dat modified = %q", files[0].Modified)
	}

	// 点错了游戏或备份、备份不见了、备份位置坏了，都说清楚。
	if _, err := f.svc.SnapshotFiles("nope", backup.SnapshotID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown game: err = %v", err)
	}
	if _, err := f.svc.SnapshotFiles(g.ID, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown snapshot: err = %v", err)
	}
	dir := f.snapDir(backup.SnapshotID)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SnapshotFiles(g.ID, backup.SnapshotID); err == nil || !strings.Contains(err.Error(), "不见了") {
		t.Errorf("missing snapshot: err = %v", err)
	}
	f.write(dir, "not a folder any more")
	if _, err := f.svc.SnapshotFiles(g.ID, backup.SnapshotID); err == nil {
		t.Error("a snapshot path that is not a folder should not list as empty")
	}
}

// 弹窗里的文字预览：读得出文件里的文字，读出空也不算错；点错了都报清楚，只读不动任何东西。
func TestSnapshotFileTextShowsReadableText(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "days 43\x00money 500\x00")
	saveBytes := f.read(filepath.Join(save, "slot1.dat"))
	g := f.add(save)
	backup := f.backup(g)

	got, err := f.svc.SnapshotFileText(g.ID, backup.SnapshotID, "slot1.dat")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Text, "days 43") || !strings.Contains(got.Text, "money 500") || got.Truncated {
		t.Errorf("text = %q truncated = %v, want the readable strings", got.Text, got.Truncated)
	}
	if after := f.read(filepath.Join(save, "slot1.dat")); after != saveBytes {
		t.Errorf("previewing must not touch the save: %q", after)
	}

	// 不是文本的文件：文字为空，不算错。
	f.write(filepath.Join(save, "bin.dat"), "\x00\x01\x02\x03")
	g = f.get(g.ID)
	backup = f.backup(g)
	got, err = f.svc.SnapshotFileText(g.ID, backup.SnapshotID, "bin.dat")
	if err != nil || got.Text != "" {
		t.Errorf("binary file: text = %q err = %v, want empty and no error", got.Text, err)
	}

	if _, err := f.svc.SnapshotFileText("nope", backup.SnapshotID, "slot1.dat"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown game: err = %v", err)
	}
	if _, err := f.svc.SnapshotFileText(g.ID, "nope", "slot1.dat"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown snapshot: err = %v", err)
	}
	if _, err := f.svc.SnapshotFileText(g.ID, backup.SnapshotID, "nope.dat"); err == nil || !strings.Contains(err.Error(), "没有") {
		t.Errorf("unknown file: err = %v", err)
	}
	if err := os.RemoveAll(f.snapDir(backup.SnapshotID)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SnapshotFileText(g.ID, backup.SnapshotID, "slot1.dat"); err == nil || !strings.Contains(err.Error(), "不见了") {
		t.Errorf("missing snapshot: err = %v", err)
	}
}

// 摘要：认得出格式的给「字段 → 值」，认不出的说明一声、不算错；点错了都报清楚，只读不动任何东西。
func TestSnapshotFileSummaryReadsByFormat(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "{\"days\":43,\"money\":500}")
	saveBytes := f.read(filepath.Join(save, "slot1.dat"))
	g := f.add(save)
	backup := f.backup(g)

	got, err := f.svc.SnapshotFileSummary(g.ID, backup.SnapshotID, "slot1.dat")
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != summary.FormatJSON || got.Note != "" || got.Root == nil || len(got.Root.Children) != 2 {
		t.Fatalf("summary = %+v, want JSON with two fields", got)
	}
	if c := got.Root.Children[0]; c.Name != "days" || c.Value != "43" || c.Kind != summary.Scalar {
		t.Errorf("first field = %+v, want days = 43", c)
	}
	// 概况里按「像进度」的优先级给：钱排在日子前面，两项都在。
	if len(got.Brief) != 2 || got.Brief[0].Name != "money" || got.Brief[1].Name != "days" || got.Hidden != 0 {
		t.Errorf("brief = %+v hidden = %d, want money, days", got.Brief, got.Hidden)
	}
	if after := f.read(filepath.Join(save, "slot1.dat")); after != saveBytes {
		t.Errorf("summarizing must not touch the save: %q", after)
	}

	// 配置式的文本和认不出格式的二进制。
	f.write(filepath.Join(save, "cfg.ini"), "[player]\nmoney=500\n")
	f.write(filepath.Join(save, "bin.dat"), "\x00\x01\x02\x03")
	g = f.get(g.ID)
	backup = f.backup(g)
	if got, err = f.svc.SnapshotFileSummary(g.ID, backup.SnapshotID, "cfg.ini"); err != nil || got.Format != summary.FormatINI {
		t.Errorf("ini file: summary = %+v err = %v, want ini", got, err)
	}
	if got, err = f.svc.SnapshotFileSummary(g.ID, backup.SnapshotID, "bin.dat"); err != nil || got.Format != "" || got.Root != nil || got.Note == "" {
		t.Errorf("binary file: summary = %+v err = %v, want no format and a note", got, err)
	}

	if _, err := f.svc.SnapshotFileSummary("nope", backup.SnapshotID, "slot1.dat"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown game: err = %v", err)
	}
	if _, err := f.svc.SnapshotFileSummary(g.ID, "nope", "slot1.dat"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown snapshot: err = %v", err)
	}
	if _, err := f.svc.SnapshotFileSummary(g.ID, backup.SnapshotID, "nope.dat"); err == nil || !strings.Contains(err.Error(), "没有") {
		t.Errorf("unknown file: err = %v", err)
	}
	if err := os.RemoveAll(f.snapDir(backup.SnapshotID)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SnapshotFileSummary(g.ID, backup.SnapshotID, "slot1.dat"); err == nil || !strings.Contains(err.Error(), "不见了") {
		t.Errorf("missing snapshot: err = %v", err)
	}
}

// 单独恢复：只把点中的那个文件放回去，别的文件不动；放回之前整套存档留了底，修改时间也跟着回去。
func TestRestoreFilesPutsOneFileBackAndLeavesTheRest(t *testing.T) {
	f := newFixture(t)
	save := f.twoSlotSave("v1")
	stamp := time.Date(2024, 9, 23, 2, 4, 6, 0, time.Local)
	if err := os.Chtimes(filepath.Join(save, "slot1.dat"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	f.write(filepath.Join(save, "slot2.dat"), "v2")

	res, err := f.svc.RestoreFiles(g.ID, backup.SnapshotID, []string{"slot1.dat"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Warning != "" {
		t.Errorf("unexpected warning %q", res.Warning)
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v1" {
		t.Errorf("slot1.dat after restore = %q, want v1", got)
	}
	if got := f.read(filepath.Join(save, "slot2.dat")); got != "v2" {
		t.Errorf("slot2.dat must not be touched, got %q", got)
	}
	if d := modTime(t, filepath.Join(save, "slot1.dat")).Sub(stamp); d > 2*time.Second || d < -2*time.Second {
		t.Errorf("slot1.dat: modified time differs by %v", d)
	}

	// 留底里是动手前的整套存档，想整套退回也做得到。
	if res.KeptID == "" {
		t.Fatal("the current save should have been kept first")
	}
	if got := f.snapshotContent(res.KeptID); got["slot1.dat"] != "v2" || got["slot2.dat"] != "v2" {
		t.Errorf("the kept copy should hold the whole save from before: %v", got)
	}
	if got := f.get(g.ID).Snapshots; len(got) != 2 {
		t.Errorf("snapshots = %d, want the backup and the kept copy", len(got))
	}
	// 存档目录里不留临时文件，旁边不留临时目录。
	if got := tree(t, save); !slices.Equal(got, []string{"slot1.dat", "slot2.dat"}) {
		t.Errorf("save dir = %v, leftover temp files?", got)
	}
	if got := neighbours(save); len(got) != 1 {
		t.Errorf("the staging dir should be cleaned up, found %v", got)
	}
}

// 游戏在运行就拦下：一个文件都不动，也不留底（根本没动手）。
func TestRestoreFilesRefusesWhileGameIsRunning(t *testing.T) {
	f := newFixture(t)
	save := f.twoSlotSave("v1")
	g := f.add(save)
	if err := f.svc.SetExeNames(g.ID, "knight.exe"); err != nil {
		t.Fatal(err)
	}
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	f.svc.loadProcs = func() (procTable, error) { return fakeProcs{"knight.exe": true}, nil }

	_, err := f.svc.RestoreFiles(g.ID, backup.SnapshotID, []string{"slot1.dat"})
	if !errors.Is(err, ErrGameRunning) {
		t.Fatalf("err = %v, want ErrGameRunning", err)
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v2" {
		t.Errorf("local save was touched although the game is running: %q", got)
	}
	if got := f.get(g.ID).Snapshots; len(got) != 1 {
		t.Errorf("snapshots = %d, want just the backup", len(got))
	}
}

// 留不了底就中止：本地存档一个字节都不动。
func TestRestoreFilesAbortsWhenItCannotKeepTheCurrentSave(t *testing.T) {
	f := newFixture(t)
	save := f.twoSlotSave("v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	// 一个超过单份上限的大文件：留底必然失败。
	big := filepath.Join(save, "huge.cache")
	f.write(big, "")
	if err := os.Truncate(big, MaxSourceBytes+1); err != nil {
		t.Fatal(err)
	}

	_, err := f.svc.RestoreFiles(g.ID, backup.SnapshotID, []string{"slot1.dat"})
	if err == nil || !strings.Contains(err.Error(), "留底") || !strings.Contains(err.Error(), "没有改动") {
		t.Errorf("err = %v, want the keep step to fail and to say nothing was changed", err)
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v2" {
		t.Errorf("local save was touched: %q", got)
	}
	if got := f.get(g.ID).Snapshots; len(got) != 1 {
		t.Errorf("snapshots = %d, want just the original backup", len(got))
	}
}

// 要的文件得在备份里。空名单、点错名字，都在动手前就拦住，不留底。
func TestRestoreFilesRejectsWhatIsNotInTheBackup(t *testing.T) {
	f := newFixture(t)
	save := f.twoSlotSave("v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")

	for _, files := range [][]string{nil, {"nope.dat"}, {"slot1.dat", "nope.dat"}, {"../slot1.dat"}, {"sub/slot1.dat"}} {
		if _, err := f.svc.RestoreFiles(g.ID, backup.SnapshotID, files); err == nil {
			t.Errorf("files %v were accepted", files)
		}
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v2" {
		t.Errorf("local save was touched: %q", got)
	}
	if got := f.get(g.ID).Snapshots; len(got) != 1 {
		t.Errorf("snapshots = %d, want just the original backup", len(got))
	}
}

// 本地已经没有的文件照样放得回去，连子目录一起重建；没点的文件不会跟着回来。
func TestRestoreFilesRecreatesMissingFiles(t *testing.T) {
	f := newFixture(t)
	save := f.twoSlotSave("v1")
	f.write(filepath.Join(save, "sub", "config.ini"), "[a]")
	g := f.add(save)
	backup := f.backup(g)
	if err := os.RemoveAll(filepath.Join(save, "sub")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(save, "slot2.dat")); err != nil {
		t.Fatal(err)
	}

	res, err := f.svc.RestoreFiles(g.ID, backup.SnapshotID, []string{"sub/config.ini", "slot2.dat"})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.read(filepath.Join(save, "sub", "config.ini")); got != "[a]" {
		t.Errorf("config.ini after restore = %q", got)
	}
	if got := f.read(filepath.Join(save, "slot2.dat")); got != "v1" {
		t.Errorf("slot2.dat after restore = %q", got)
	}
	if res.KeptID == "" {
		t.Error("slot1.dat was still there, so the current save should have been kept")
	}

	// 整个存档目录都没了也一样：只放回点中的那个，没什么可留底就不留。
	if err := os.RemoveAll(save); err != nil {
		t.Fatal(err)
	}
	res, err = f.svc.RestoreFiles(g.ID, backup.SnapshotID, []string{"slot1.dat"})
	if err != nil {
		t.Fatal(err)
	}
	if res.KeptID != "" {
		t.Errorf("there was nothing to keep, got KeptID %q", res.KeptID)
	}
	if got := tree(t, save); !slices.Equal(got, []string{"slot1.dat"}) {
		t.Errorf("save dir = %v, want only the file that was picked", got)
	}
}

// 现有的文件挪不开（比如被别的程序占着）：中止，已经换好的也换回去，本地一个字节都不动，不留残渣。
func TestRestoreFilesLeavesLocalSaveAloneWhenAFileCannotBeMoved(t *testing.T) {
	f := newFixture(t)
	save := f.twoSlotSave("v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	f.write(filepath.Join(save, "slot2.dat"), "v2")
	f.failRename(movesAside(filepath.Join(save, "slot2.dat")))

	_, err := f.svc.RestoreFiles(g.ID, backup.SnapshotID, []string{"slot1.dat", "slot2.dat"})
	if err == nil || !strings.Contains(err.Error(), "没有改动") {
		t.Fatalf("err = %v, want an aborted restore", err)
	}
	for _, name := range []string{"slot1.dat", "slot2.dat"} {
		if got := f.read(filepath.Join(save, name)); got != "v2" {
			t.Errorf("%s = %q, want the file from before restoring", name, got)
		}
	}
	if got := tree(t, save); !slices.Equal(got, []string{"slot1.dat", "slot2.dat"}) {
		t.Errorf("save dir = %v, leftover temp files?", got)
	}
	if got := neighbours(save); len(got) != 1 {
		t.Errorf("the staging dir should be cleaned up, found %v", got)
	}
}

// 新文件顶不上去：已经换好的全部换回来，本地回到动手前的样子。
func TestRestoreFilesRollsBackWhenAFileCannotBeMovedIn(t *testing.T) {
	f := newFixture(t)
	save := f.twoSlotSave("v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	f.write(filepath.Join(save, "slot2.dat"), "v2")
	f.failRename(func(oldpath, _ string) bool {
		return strings.HasSuffix(oldpath, stagingSuffix+string(filepath.Separator)+"slot2.dat")
	})

	_, err := f.svc.RestoreFiles(g.ID, backup.SnapshotID, []string{"slot1.dat", "slot2.dat"})
	if err == nil || !strings.Contains(err.Error(), "回滚") {
		t.Fatalf("err = %v, want a rolled-back restore", err)
	}
	for _, name := range []string{"slot1.dat", "slot2.dat"} {
		if got := f.read(filepath.Join(save, name)); got != "v2" {
			t.Errorf("%s = %q, want the file from before restoring", name, got)
		}
	}
	if got := tree(t, save); !slices.Equal(got, []string{"slot1.dat", "slot2.dat"}) {
		t.Errorf("save dir = %v, leftover temp files?", got)
	}
	if got := neighbours(save); len(got) != 1 {
		t.Errorf("the staging dir should be cleaned up, found %v", got)
	}
}

// 最坏的情况：第二个文件顶不上去，第一个挪开的原件又放不回去。
// 原文件还在挪开的位置上，留底里也有一份，位置要告诉用户。
func TestRestoreFilesReportsWhenEvenTheRollbackFails(t *testing.T) {
	f := newFixture(t)
	save := f.twoSlotSave("v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	f.write(filepath.Join(save, "slot2.dat"), "v2")
	slot1 := filepath.Join(save, "slot1.dat")
	f.failRename(func(oldpath, _ string) bool {
		return strings.HasSuffix(oldpath, stagingSuffix+string(filepath.Separator)+"slot2.dat") || oldpath == slot1+oldSuffix
	})

	_, err := f.svc.RestoreFiles(g.ID, backup.SnapshotID, []string{"slot1.dat", "slot2.dat"})
	if err == nil || !strings.Contains(err.Error(), "没能回到原来的样子") || !strings.Contains(err.Error(), slot1+oldSuffix) {
		t.Fatalf("err = %v, want it to say where the original file sits now", err)
	}
	if got := f.read(slot1 + oldSuffix); got != "v2" {
		t.Errorf("the original slot1.dat should still sit next to the new one, got %q", got)
	}
	if got := f.read(filepath.Join(save, "slot2.dat")); got != "v2" {
		t.Errorf("slot2.dat should have been put back, got %q", got)
	}
	if got := neighbours(save); len(got) != 1 {
		t.Errorf("the staging dir should be cleaned up, found %v", got)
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

// 备份不见了或者里面的文件被改过：不恢复，本地存档不动。
func TestRestoreFilesRefusesBrokenSnapshot(t *testing.T) {
	f := newFixture(t)
	save := f.twoSlotSave("v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	dir := f.snapDir(backup.SnapshotID)

	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RestoreFiles(g.ID, backup.SnapshotID, []string{"slot1.dat"}); err == nil || !strings.Contains(err.Error(), "不见了") {
		t.Errorf("missing snapshot: err = %v", err)
	}
	f.write(filepath.Join(dir, "slot1.dat"), "tampered")
	if _, err := f.svc.RestoreFiles(g.ID, backup.SnapshotID, []string{"slot1.dat"}); err == nil || !strings.Contains(err.Error(), "校验值") {
		t.Errorf("tampered snapshot: err = %v", err)
	}
	if got := f.read(filepath.Join(save, "slot1.dat")); got != "v2" {
		t.Errorf("local save was touched: %q", got)
	}
	if got := f.get(g.ID).Snapshots; len(got) != 1 {
		t.Errorf("snapshots = %d, want just the original backup", len(got))
	}
}

func TestBackupKeepsTheSaveItReplaces(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)
	slot := g.Slots[0]

	first := f.backup(g)
	time.Sleep(5 * time.Millisecond)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	second := f.backup(g)
	if second.Status != StatusSaved || second.SnapshotID == first.SnapshotID {
		t.Fatalf("second backup = %+v, want a new snapshot", second)
	}

	after := f.get(g.ID)
	if len(after.Snapshots) != 2 {
		t.Fatalf("snapshots = %d, want 2", len(after.Snapshots))
	}
	if after.Snapshots[0].ID != second.SnapshotID || after.Snapshots[1].ID != first.SnapshotID {
		t.Errorf("snapshots should be listed newest first, got %s before %s", after.Snapshots[0].ID, after.Snapshots[1].ID)
	}
	var inSlot SnapshotView
	for _, s := range after.Snapshots {
		if s.SlotID == slot.ID {
			inSlot = s
		}
	}
	if inSlot.ID != second.SnapshotID {
		t.Errorf("the slot should hold the newest snapshot, got %+v", inSlot)
	}
	if old := after.Snapshots[1]; old.SlotID != "" || old.Origin != store.OriginReplaced {
		t.Errorf("the replaced snapshot should be kept with origin replaced, got %+v", old)
	}
}

func TestBackupSkipsWhenNothingChanged(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)
	if len(g.Slots) != 1 {
		t.Fatalf("a new game should have one hidden slot for its current backup, got %d", len(g.Slots))
	}

	first := f.backup(g)
	again := f.backup(g)
	if again.Status != StatusUnchanged || again.SnapshotID != first.SnapshotID {
		t.Errorf("backing up an unchanged save = %+v, want unchanged/%s", again, first.SnapshotID)
	}
	if got := f.get(g.ID).Snapshots; len(got) != 1 {
		t.Errorf("snapshots = %d, want 1: an identical save must not push the old one into 留底", len(got))
	}
}

// 同步存档：当前备份就是游戏存档的一份整套备份；没变就不重复存，变了就用新的换掉旧的，旧的进留底。
func TestSyncBackupReplacesCurrentAndKeepsTheOldOne(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)

	first, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != StatusSaved || first.SnapshotID == "" {
		t.Fatalf("first sync = %+v, want saved", first)
	}
	after := f.get(g.ID)
	if len(after.Slots) != 1 {
		t.Errorf("slots = %d, want 1: sync should reuse the hidden slot", len(after.Slots))
	}
	current := after.Snapshots[0]
	if current.ID != first.SnapshotID || current.SlotID == "" {
		t.Errorf("the synced snapshot should be the current backup: %+v", current)
	}

	// 存档没变：不重复存。
	again, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != StatusUnchanged || again.SnapshotID != first.SnapshotID {
		t.Errorf("syncing an unchanged save = %+v, want unchanged and the same snapshot", again)
	}
	if got := len(f.get(g.ID).Snapshots); got != 1 {
		t.Errorf("snapshots = %d, want 1: an identical save must not create a new snapshot", got)
	}

	// 存档变了：当前备份换成新的，旧的一份进留底。
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	next, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != StatusSaved || next.SnapshotID == "" || next.SnapshotID == first.SnapshotID {
		t.Errorf("sync after the save changed = %+v, want a new snapshot", next)
	}
	after = f.get(g.ID)
	if got := len(after.Snapshots); got != 2 {
		t.Fatalf("snapshots = %d, want 2 (current + kept)", got)
	}
	if after.Snapshots[0].ID != next.SnapshotID || after.Snapshots[0].SlotID == "" {
		t.Errorf("the new snapshot should be the current one: %+v", after.Snapshots[0])
	}
	if old := after.Snapshots[1]; old.ID != first.SnapshotID || old.SlotID != "" || old.Origin != store.OriginReplaced {
		t.Errorf("the old current snapshot should be kept with origin replaced, got %+v", old)
	}
	if got := f.snapshotContent(next.SnapshotID)["slot1.dat"]; got != "v2" {
		t.Errorf("the new backup holds %q, want v2", got)
	}
}

func TestBackupIsNotBlockedButReportsARunningGame(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)
	if err := f.svc.SetExeNames(g.ID, "knight.exe"); err != nil {
		t.Fatal(err)
	}
	f.svc.loadProcs = func() (procTable, error) { return fakeProcs{"knight.exe": true}, nil }

	res, err := f.svc.Backup(g.ID, g.Slots[0].ID)
	if err != nil {
		t.Fatalf("backup only reads, so it must not be blocked: %v", err)
	}
	if !slices.Equal(res.Running, []string{"knight.exe"}) {
		t.Errorf("the result should carry the running hint so the UI can warn: %+v", res)
	}
}

// 轮询用的查询：只返回在运行的游戏，游戏退出之后就不再出现在结果里。
func TestRunningGamesOnlyListsWhatIsRunning(t *testing.T) {
	f := newFixture(t)
	knight := f.add(f.newSaveDir("Knight", "v1"))
	farm := f.add(f.newSaveDir("Farm", "v1"))
	for _, g := range []GameView{knight, farm} {
		if err := f.svc.SetExeNames(g.ID, strings.ToLower(filepath.Base(g.Path))+".exe"); err != nil {
			t.Fatal(err)
		}
	}

	// 什么都没在运行：结果为空。
	f.svc.loadProcs = func() (procTable, error) { return fakeProcs{}, nil }
	if got, err := f.svc.RunningGames(); err != nil || len(got) != 0 {
		t.Errorf("nothing running: %v %v", got, err)
	}

	// 冒出一款：结果里只有它。
	f.svc.loadProcs = func() (procTable, error) { return fakeProcs{"farm.exe": true}, nil }
	got, err := f.svc.RunningGames()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !slices.Equal(got[farm.ID], []string{"farm.exe"}) {
		t.Errorf("farm running: %v", got)
	}

	// 退出了：结果又是空的。
	f.svc.loadProcs = func() (procTable, error) { return fakeProcs{}, nil }
	if got, err := f.svc.RunningGames(); err != nil || len(got) != 0 {
		t.Errorf("after exiting: %v %v", got, err)
	}
}

func TestBackupRefusesMissingOrOversizedSaveDir(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)

	if err := os.RemoveAll(save); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Backup(g.ID, g.Slots[0].ID); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Errorf("missing dir: err = %v", err)
	}
	if _, err := f.svc.SyncBackup(g.ID); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Errorf("missing dir: sync err = %v", err)
	}

	f.write(filepath.Join(save, "slot1.dat"), "v1")
	big := filepath.Join(save, "huge.cache")
	f.write(big, "")
	if err := os.Truncate(big, MaxSourceBytes+1); err != nil {
		t.Fatal(err)
	}
	if !f.get(g.ID).TooLarge {
		t.Error("the view should flag the game as too large to back up")
	}
	if _, err := f.svc.Backup(g.ID, g.Slots[0].ID); !errors.Is(err, archive.ErrTooLarge) {
		t.Errorf("oversized dir: err = %v, want archive.ErrTooLarge", err)
	}
	if _, err := f.svc.SyncBackup(g.ID); !errors.Is(err, archive.ErrTooLarge) {
		t.Errorf("oversized dir: sync err = %v, want archive.ErrTooLarge", err)
	}
}

func TestRefreshAddsMergesAndHonoursIgnore(t *testing.T) {
	f := newFixture(t)
	f.write(filepath.Join(f.roots.LocalLow, "Team Cherry", "Hollow Knight", "Player.log"), "log")
	f.write(filepath.Join(f.roots.LocalLow, "ExampleStudio", "示例游戏", "x.dat"), "x")

	res, err := f.svc.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 2 {
		t.Fatalf("first refresh: added %d, want 2", res.Added)
	}
	hk := f.byName("Hollow Knight")
	if hk.Source != store.SourceAuto || !hk.Trusted || hk.Kind != "unity" || hk.SteamAppID != "367520" {
		t.Errorf("Hollow Knight = %+v", hk)
	}
	if len(hk.Slots) != 1 || !hk.Present || hk.LocalFiles != 1 || hk.Running == nil {
		t.Errorf("a freshly found game should have one hidden slot and its local state filled in: %+v", hk)
	}
	mc := f.byName("示例游戏")
	if mc.Trusted {
		t.Errorf("a Unity folder without Player.log should come in as unconfirmed: %+v", mc)
	}

	// 再嗅探一遍：不重复加，用户改过的名字保留。
	if err := f.svc.RenameGame(hk.ID, "空洞骑士"); err != nil {
		t.Fatal(err)
	}
	res, err = f.svc.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	// 列表按名称排序，改了名字次序会变，所以按 ID 找，不按下标。
	renamed, _ := f.svc.store.Library().Find(hk.ID)
	games, err := f.svc.ListGames()
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 0 || len(games) != 2 || renamed.Name != "空洞骑士" {
		t.Fatalf("second refresh should add nothing and keep the custom name: added %d, listed %d, renamed = %+v", res.Added, len(games), renamed)
	}
	if !renamed.NameEdited {
		t.Error("renaming a game should mark its name as edited so language switching never overrides it")
	}

	// 移除之后不会被加回来；新装的游戏会被加进来。
	if err := f.svc.RemoveGame(mc.ID, false); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(f.roots.LocalLow, "Nintendo", "Pikmin", "Player.log"), "log")
	f.write(filepath.Join(f.roots.LocalLow, "Nintendo", "Pikmin", "slot1.dat"), "v1")
	res, err = f.svc.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	games, err = f.svc.ListGames()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, g := range games {
		names = append(names, g.Name)
	}
	if res.Added != 1 || !slices.Equal(names, []string{"Pikmin", "空洞骑士"}) {
		t.Fatalf("third refresh: added %d, games %v", res.Added, names)
	}
}

func TestManuallyAddedGameComesOffTheIgnoreList(t *testing.T) {
	f := newFixture(t)
	// 一款 Unity 游戏：先嗅探到，再移除（进忽略列表），最后由用户手动加回来。
	pikmin := f.newUnityGame("Pikmin", "v1")
	dir := pikmin.Path
	key := scan.NormPath(dir)
	if err := f.svc.RemoveGame(pikmin.ID, false); err != nil {
		t.Fatal(err)
	}
	if res, err := f.svc.Refresh(); err != nil || res.Added != 0 {
		t.Fatalf("a removed game must not come back by scanning: added %d, err %v", res.Added, err)
	}

	back := f.add(dir)
	if slices.Contains(f.svc.store.Library().Ignored, key) {
		t.Errorf("manually adding a game should take it off the ignore list, got %v", f.svc.store.Library().Ignored)
	}
	if back.Kind != "" {
		t.Fatalf("a manually added game starts without an engine hint, got %q", back.Kind)
	}
	// 既然加回来了，再嗅探时就要照常把引擎线索、进程名补上。
	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	got := f.get(back.ID)
	if got.Kind != "unity" {
		t.Errorf("after a refresh the manually re-added game should pick up the engine hint, got %q", got.Kind)
	}
}

func TestRemoveGameWithSnapshotsNeedsExplicitConsent(t *testing.T) {
	f := newFixture(t)
	pikmin := f.newUnityGame("Pikmin", "v1")
	backup := f.backup(pikmin)
	owner := f.owner(backup.SnapshotID) // 游戏移出库之后就查不到它的文件夹了，先记下

	if err := f.svc.RemoveGame(pikmin.ID, false); err == nil {
		t.Fatal("removing a game that still has snapshots should fail without deleteSnapshots")
	}
	if got := f.get(pikmin.ID).Snapshots; len(got) != 1 {
		t.Fatal("the game and its snapshot must survive a refused removal")
	}
	if err := f.svc.RemoveGame(pikmin.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.svc.store.SnapshotDir(owner, backup.SnapshotID)); err == nil {
		t.Error("the snapshots should be deleted along with the game")
	}
	res, err := f.svc.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 0 {
		t.Errorf("the removed game should not be re-added: added %d", res.Added)
	}
	if games, _ := f.svc.ListGames(); len(games) != 0 {
		t.Errorf("the removed game came back on refresh: %+v", games)
	}
}

func TestAddGame(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("My Game", "v1")

	g := f.add(save)
	if g.Source != store.SourceManual || !g.Trusted || g.Name != "My Game" || len(g.Slots) != 1 {
		t.Errorf("added game = %+v", g)
	}
	if !g.Present || g.LocalSize != 2 || g.LocalFiles != 1 || g.LocalTime == "" {
		t.Errorf("local state of the added game = %+v", g)
	}

	// 同一个目录加两次只算一条。
	if again := f.add(save); again.ID != g.ID {
		t.Errorf("adding the same folder twice gave two games: %s and %s", g.ID, again.ID)
	}
	for _, bad := range []string{
		f.roots.Home, f.roots.LocalLow, filepath.Dir(f.roots.Home), f.svc.store.Root(),
		filepath.Join(save, "slot1.dat"), filepath.Join(f.home, "nowhere"),
		"", "  ", ".", "relative/dir",
	} {
		if _, err := f.svc.AddGame(bad); err == nil {
			t.Errorf("AddGame(%q) should be refused", bad)
		}
	}

	if err := os.RemoveAll(save); err != nil {
		t.Fatal(err)
	}
	if f.get(g.ID).Present {
		t.Error("a manually added game whose folder is gone should not be Present")
	}
}

func TestSetExeNames(t *testing.T) {
	f := newFixture(t)
	g := f.add(f.newSaveDir("My Game", "v1"))

	// 带空格的进程名要完整保留；逗号、分号、换行才是分隔符；重复的不收。
	input := "Stardew Valley, knight64\nKnight64；LAUNCHER, launcher"
	if err := f.svc.SetExeNames(g.ID, input); err != nil {
		t.Fatal(err)
	}
	want := []string{"knight64.exe", "launcher.exe", "stardew valley.exe"}
	if got := f.get(g.ID).ExeNames; !slices.Equal(got, want) {
		t.Errorf("ExeNames = %v, want %v", got, want)
	}
	if err := f.svc.SetExeNames(g.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := f.get(g.ID).ExeNames; got == nil || len(got) != 0 {
		t.Errorf("clearing should leave an empty list, not %v", got)
	}
}

func TestKeptAndCurrentBackupManagement(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("My Game", "v1")
	g := f.add(save)

	// 备份两次产生一份被顶替的，恢复一次产生一份恢复前的。
	first := f.backup(g)
	time.Sleep(5 * time.Millisecond)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	second := f.backup(g)
	if _, err := f.svc.Restore(g.ID, first.SnapshotID); err != nil {
		t.Fatal(err)
	}
	if got := len(f.get(g.ID).Snapshots); got != 3 {
		t.Fatalf("snapshots = %d, want 1 current + 2 kept", got)
	}

	// 清空留底只动留底，不动当前备份。
	if err := f.svc.ClearKept(g.ID); err != nil {
		t.Fatal(err)
	}
	g = f.get(g.ID)
	if len(g.Snapshots) != 1 || g.Snapshots[0].ID != second.SnapshotID {
		t.Fatalf("after clearing only the current backup should remain: %+v", g.Snapshots)
	}
	// 当前备份还在时不能移除它用的存档位。
	if err := f.svc.RemoveSlot(g.ID, g.Slots[0].ID); err == nil {
		t.Error("removing a slot that holds the current backup should fail")
	}
	if err := f.svc.DeleteSnapshot(g.ID, second.SnapshotID); err != nil {
		t.Fatal(err)
	}
	if got := f.get(g.ID).Snapshots; len(got) != 0 {
		t.Errorf("snapshots after delete = %+v", got)
	}
	if err := f.svc.RemoveSlot(g.ID, g.Slots[0].ID); err == nil {
		t.Error("the last slot must stay")
	}
}

func TestStorageAndPickFolder(t *testing.T) {
	f := newFixture(t)
	g := f.add(f.newSaveDir("My Game", "v1"))
	backup := f.backup(g)

	info, err := f.svc.Storage()
	if err != nil {
		t.Fatal(err)
	}
	if info.Root != f.svc.store.Root() || info.Count != 1 || info.Used <= 0 {
		t.Errorf("storage = %+v, want one snapshot taking some space in %s", info, f.svc.store.Root())
	}
	if stats, err := archive.InspectDir(f.snapDir(backup.SnapshotID)); err != nil || stats.Size != info.Used {
		t.Errorf("the snapshot files on disk should account for the whole usage: err %v stats %+v", err, stats)
	}

	if _, err := f.svc.PickFolder(); err == nil {
		t.Error("without a picker wired up PickFolder should say so instead of doing nothing")
	}
	var gotTitle, gotDir string
	f.svc.SetFolderPicker(func(title, startDir string) (string, error) {
		gotTitle, gotDir = title, startDir
		return `D:\Some Game\Saves`, nil
	})
	if got, err := f.svc.PickFolder(); err != nil || got != `D:\Some Game\Saves` {
		t.Errorf("PickFolder = %q, %v", got, err)
	}
	// 挑的是游戏的存档目录，所以对话框从「文档」打开。
	if gotTitle != "选择存档目录" || gotDir != f.roots.Documents {
		t.Errorf("picker asked for %q in %q", gotTitle, gotDir)
	}
}

func TestBrokenStoreIsReportedNotHidden(t *testing.T) {
	cause := errors.New("存档库索引已损坏")
	svc := New(store.Broken(cause), scan.Roots{Home: t.TempDir()}, Env{})

	// 界面一打开就调这三个；它们必须把原因报上来，而不是装作一个空库。
	if games, err := svc.ListGames(); !errors.Is(err, cause) || len(games) != 0 {
		t.Errorf("ListGames = %d games, %v; want the cause", len(games), err)
	}
	if _, err := svc.Refresh(); !errors.Is(err, cause) {
		t.Errorf("Refresh: %v, want the cause", err)
	}
	if _, err := svc.Storage(); !errors.Is(err, cause) {
		t.Errorf("Storage: %v, want the cause", err)
	}
	if err := svc.RenameGame("g", "x"); !errors.Is(err, cause) {
		t.Errorf("RenameGame: %v, want the cause", err)
	}
}

func TestRefreshMarksSteamPlatform(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.roots.Steam, "steamapps", "common", "SampleGame")
	f.write(filepath.Join(install, "SampleGame.exe"), "x")
	f.write(filepath.Join(f.roots.Steam, "steamapps", "appmanifest_424242.acf"), `"AppState"
{
	"appid"		"424242"
	"name"		"SampleGame"
	"installdir"	"SampleGame"
}
`)
	f.write(filepath.Join(f.roots.LocalLow, "Studio", "SampleGame", "slot1.dat"), "v1")
	f.write(filepath.Join(f.roots.LocalLow, "Studio", "SampleGame", "Player.log"), "log")

	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	if g := f.byName("SampleGame"); g.Platform != scan.PlatformSteam {
		t.Errorf("Platform = %q, want %q", g.Platform, scan.PlatformSteam)
	}

	manual, err := f.svc.AddGame(f.newSaveDir("NoPlatform", "v1"))
	if err != nil {
		t.Fatal(err)
	}
	if manual.Platform != "" {
		t.Errorf("a manually added game without install info should have no platform, got %q", manual.Platform)
	}
}

func TestListGamesIncludesSlotCountAndLimit(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "Princess")
	f.write(filepath.Join(install, "package.json"), `{"main":"www/index.html"}`)
	f.write(filepath.Join(install, "www", "js", "rpg_core.js"), "x")
	f.write(filepath.Join(install, "www", "js", "rpg_managers.js"), "DataManager.maxSavefiles = function() {\n    return 20;\n};")
	save := filepath.Join(install, "www", "save")
	f.write(filepath.Join(save, "file1.rpgsave"), "one")
	f.write(filepath.Join(save, "file6.rpgsave"), "six")
	f.write(filepath.Join(save, "global.rpgsave"), "global")
	f.write(filepath.Join(save, "config.rpgsave"), "config")
	g := f.add(save)
	if err := f.svc.store.Update(func(l *store.Library) error {
		for i := range l.Games {
			if l.Games[i].ID == g.ID {
				l.Games[i].Kind = scan.KindRPGMaker
				l.Games[i].InstallDir = install
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SyncBackup(g.ID); err != nil {
		t.Fatal(err)
	}
	v := f.get(g.ID)
	if v.SlotCount != 2 || v.SlotLimit != 20 {
		t.Errorf("slotCount=%d slotLimit=%d, want 2 and 20", v.SlotCount, v.SlotLimit)
	}

	other := f.add(f.newSaveDir("Knight", `{"progress":5}`))
	if _, err := f.svc.SyncBackup(other.ID); err != nil {
		t.Fatal(err)
	}
	ov := f.get(other.ID)
	if ov.SlotCount != 0 || ov.SlotLimit != 0 {
		t.Errorf("unknown limit game slotCount=%d slotLimit=%d, want 0 and 0", ov.SlotCount, ov.SlotLimit)
	}
}

// 逸剑风云决：Unreal 游戏，SaveGames 下 0.sav 到 29.sav 是手动存档位，30.sav 到 59.sav 是环形自动存档，JHSaveConfig.sav 是存档列表配置。
func TestWanderingSwordSlotCountAndLimit(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "Wandering Sword")
	f.write(filepath.Join(install, "JH.exe"), "exe")
	save := filepath.Join(f.home, "saves", "Wandering_Sword", "Saved")
	steamID := filepath.Join(save, "76561198000000000", "SaveGames")
	f.write(filepath.Join(steamID, "0.sav"), "one")
	f.write(filepath.Join(steamID, "1.sav"), "two")
	f.write(filepath.Join(steamID, "29.sav"), "manual")
	// 30.sav..59.sav 是环形自动存档：修改时间从旧到新是 50..59 再回卷到 30..49。
	base := time.Now().Add(-2 * time.Hour)
	ringOrder := []int{50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49}
	for seq, n := range ringOrder {
		p := filepath.Join(steamID, fmt.Sprintf("%d.sav", n))
		f.write(p, "auto")
		at := base.Add(time.Duration(seq) * time.Minute)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	f.write(filepath.Join(steamID, "JHSaveConfig.sav"), "config")
	f.write(filepath.Join(steamID, "steam_autocloud.vdf"), "cloud")
	f.write(filepath.Join(save, "Config", "WindowsNoEditor", "Engine.ini"), "[Core]")

	g := f.add(save)
	if err := f.svc.store.Update(func(l *store.Library) error {
		for i := range l.Games {
			if l.Games[i].ID == g.ID {
				l.Games[i].Kind = "unreal"
				l.Games[i].InstallDir = install
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SyncBackup(g.ID); err != nil {
		t.Fatal(err)
	}
	v := f.get(g.ID)
	if v.SlotCount != 3 || v.SlotLimit != 30 {
		t.Errorf("slotCount=%d slotLimit=%d, want 3 and 30", v.SlotCount, v.SlotLimit)
	}
	if len(v.Snapshots) != 1 {
		t.Fatalf("snapshots = %d, want 1", len(v.Snapshots))
	}
	layout, err := f.svc.SnapshotSaves(g.ID, v.Snapshots[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	auto := 0
	for _, slot := range layout.Slots {
		if slot.Auto {
			auto++
		}
	}
	if layout.SlotLimit != 30 || len(layout.Slots) != 33 || auto != 30 {
		t.Errorf("layout slotLimit=%d slots=%d auto=%d, want 30, 33 and 30", layout.SlotLimit, len(layout.Slots), auto)
	}
}
