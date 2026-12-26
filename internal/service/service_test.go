package service

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// fakeProcs 是进程表的桩：里面是「正在运行」的进程名。
type fakeProcs map[string]bool

func (f fakeProcs) Running(exeNames []string, _ string) []string {
	var hits []string
	for _, n := range exeNames {
		if f[strings.ToLower(n)] {
			hits = append(hits, strings.ToLower(n))
		}
	}
	return hits
}

type fixture struct {
	t     *testing.T
	svc   *Service
	home  string
	roots scan.Roots
	env   Env
}

// newFixture 在临时目录里搭一套假的系统目录和一个空的存储，设置文件也在临时目录里；
// 进程表和文件占用都是「什么都没在运行」。
func newFixture(t *testing.T) fixture {
	t.Helper()
	home := t.TempDir()
	roots := scan.Roots{
		Home:       home,
		LocalLow:   filepath.Join(home, "LocalLow"),
		Roaming:    filepath.Join(home, "Roaming"),
		Local:      filepath.Join(home, "Local"),
		Documents:  filepath.Join(home, "Documents"),
		SavedGames: filepath.Join(home, "Saved Games"),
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
	return fixture{t: t, svc: svc, home: home, roots: roots, env: env}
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

// archiveContent 解开一份快照，返回里面每个文件的内容。
func (f fixture) archiveContent(id string) map[string]string {
	f.t.Helper()
	dest := filepath.Join(f.t.TempDir(), "unzipped")
	if err := archive.Extract(f.svc.store.ArchivePath(id), dest); err != nil {
		f.t.Fatal(err)
	}
	out := map[string]string{}
	for _, rel := range tree(f.t, dest) {
		out[rel] = f.read(filepath.Join(dest, filepath.FromSlash(rel)))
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
	if got := f.archiveContent(backup.SnapshotID); got["slot1.dat"] != "first playthrough" {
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
	if got := f.archiveContent(res.KeptID); got["slot1.dat"] != "second playthrough" || got["extra.dat"] != "added later" {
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

func TestRestoreRefusesBrokenArchive(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("Knight", "v1")
	g := f.add(save)
	backup := f.backup(g)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	path := f.svc.store.ArchivePath(backup.SnapshotID)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Restore(g.ID, backup.SnapshotID); err == nil || !strings.Contains(err.Error(), "不见了") {
		t.Errorf("missing archive: err = %v", err)
	}
	if !f.get(g.ID).Snapshots[0].Missing {
		t.Error("the snapshot should be flagged as missing")
	}

	f.write(path, "not a zip any more")
	if _, err := f.svc.Restore(g.ID, backup.SnapshotID); err == nil || !strings.Contains(err.Error(), "校验值") {
		t.Errorf("corrupted archive: err = %v", err)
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

	first := f.backup(g)
	again := f.backup(g)
	if again.Status != StatusUnchanged || again.SnapshotID != first.SnapshotID {
		t.Errorf("backing up an unchanged save = %+v, want unchanged/%s", again, first.SnapshotID)
	}
	if got := f.get(g.ID).Snapshots; len(got) != 1 {
		t.Errorf("snapshots = %d, want 1: an identical save must not push the old one into 留底", len(got))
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
	if len(hk.Slots) != 3 || !hk.Present || hk.LocalFiles != 1 || hk.Running == nil {
		t.Errorf("a freshly found game should have three empty slots and its local state filled in: %+v", hk)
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

	// 移除之后不会被加回来；新装的游戏会被加进来。
	if err := f.svc.RemoveGame(mc.ID, false); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(f.roots.LocalLow, "Nintendo", "Pikmin", "Player.log"), "log")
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

	if err := f.svc.RemoveGame(pikmin.ID, false); err == nil {
		t.Fatal("removing a game that still has snapshots should fail without deleteSnapshots")
	}
	if got := f.get(pikmin.ID).Snapshots; len(got) != 1 {
		t.Fatal("the game and its snapshot must survive a refused removal")
	}
	if err := f.svc.RemoveGame(pikmin.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.svc.store.ArchivePath(backup.SnapshotID)); err == nil {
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
	if g.Source != store.SourceManual || !g.Trusted || g.Name != "My Game" || len(g.Slots) != 3 {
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

func TestSlotsAndKeptManagement(t *testing.T) {
	f := newFixture(t)
	save := f.newSaveDir("My Game", "v1")
	g := f.add(save)

	if err := f.svc.AddSlot(g.ID); err != nil {
		t.Fatal(err)
	}
	g = f.get(g.ID)
	if len(g.Slots) != 4 || g.Slots[3].Name != "插槽 4" {
		t.Fatalf("slots = %+v", g.Slots)
	}
	if err := f.svc.RenameSlot(g.ID, g.Slots[3].ID, "通关前"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RemoveSlot(g.ID, g.Slots[2].ID); err != nil {
		t.Fatal(err)
	}
	g = f.get(g.ID)
	if got := []string{g.Slots[0].Name, g.Slots[1].Name, g.Slots[2].Name}; !slices.Equal(got, []string{"插槽 1", "插槽 2", "通关前"}) {
		t.Errorf("slots = %v", got)
	}

	// 备份两次产生一份被顶替的，恢复一次产生一份恢复前的。
	first := f.backup(g)
	time.Sleep(5 * time.Millisecond)
	f.write(filepath.Join(save, "slot1.dat"), "v2")
	second := f.backup(g)
	if _, err := f.svc.Restore(g.ID, first.SnapshotID); err != nil {
		t.Fatal(err)
	}
	if got := len(f.get(g.ID).Snapshots); got != 3 {
		t.Fatalf("snapshots = %d, want 1 in the slot + 2 kept", got)
	}

	// 清空留底只动留底，不动插槽里的。
	if err := f.svc.ClearKept(g.ID); err != nil {
		t.Fatal(err)
	}
	g = f.get(g.ID)
	if len(g.Snapshots) != 1 || g.Snapshots[0].ID != second.SnapshotID {
		t.Fatalf("after clearing only the snapshot in the slot should remain: %+v", g.Snapshots)
	}
	// 插槽里还有存档时不能移除插槽。
	if err := f.svc.RemoveSlot(g.ID, g.Slots[0].ID); err == nil {
		t.Error("removing a slot that holds a snapshot should fail")
	}
	if err := f.svc.DeleteSnapshot(g.ID, second.SnapshotID); err != nil {
		t.Fatal(err)
	}
	if got := f.get(g.ID).Snapshots; len(got) != 0 {
		t.Errorf("snapshots after delete = %+v", got)
	}
	// 还剩三个插槽，可以再移除两个，最后一个必须留着。
	for range 2 {
		if err := f.svc.RemoveSlot(g.ID, f.get(g.ID).Slots[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.get(g.ID).Slots; len(got) != 1 || got[0].Name != "通关前" {
		t.Fatalf("slots = %+v, want only 通关前", got)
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
		t.Errorf("storage = %+v, want one archive taking some space in %s", info, f.svc.store.Root())
	}
	if st, err := os.Stat(f.svc.store.ArchivePath(backup.SnapshotID)); err != nil || st.Size() != info.Used {
		t.Errorf("the archive on disk should account for the whole usage: err %v", err)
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
