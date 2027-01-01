package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/config"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// hasProblem 判断检查结果里有没有提到 want 这几个字的拒绝理由。
func hasProblem(c DataDirCheck, want string) bool {
	return slices.ContainsFunc(c.Problems, func(p string) bool { return strings.Contains(p, want) })
}

func TestCheckDataDirExplainsWhyALocationWillNotDo(t *testing.T) {
	f := newFixture(t)
	saveDir := f.newSaveDir("Sample Quest", "v1")
	f.add(saveDir)
	notes := filepath.Join(f.home, "notes.txt")
	f.write(notes, "not a folder")
	cur := f.svc.store.Root()

	cases := []struct {
		name, path, want string
	}{
		{"a relative path", "somewhere", "完整的路径"},
		{"where it already is", cur, "就是现在存放的位置"},
		{"the parent of where it is", filepath.Dir(cur), "互相包含"},
		{"inside where it is", filepath.Join(cur, "nested"), "互相包含"},
		{"a system folder", f.roots.Documents, "系统的文件夹"},
		{"a folder holding a game's saves", f.home, "Sample Quest 的存档目录在它里面"},
		{"inside a game's saves", filepath.Join(saveDir, "backup"), "Sample Quest 的存档目录里面"},
		{"a drive root", filepath.VolumeName(cur) + string(filepath.Separator), "盘符根目录"},
		{"a file", notes, "不是文件夹"},
	}
	for _, c := range cases {
		got, err := f.svc.CheckDataDir(c.path)
		if err != nil {
			t.Errorf("%s: CheckDataDir: %v", c.name, err)
			continue
		}
		if !hasProblem(got, c.want) {
			t.Errorf("%s: CheckDataDir(%s) = %+v, want a problem mentioning %q", c.name, c.path, got.Problems, c.want)
		}
		if got.SameAsCurrent != (c.name == "where it already is") {
			t.Errorf("%s: SameAsCurrent = %v", c.name, got.SameAsCurrent)
		}
	}
}

func TestCheckDataDirDescribesWhatIsThere(t *testing.T) {
	f := newFixture(t)

	// 文件夹还不存在。
	missing := filepath.Join(f.home, "elsewhere", "SaveHub")
	got, err := f.svc.CheckDataDir(missing)
	if err != nil || !got.Empty || got.HasLibrary || len(got.Problems) > 0 {
		t.Errorf("CheckDataDir(missing) = %+v, %v; want an empty place with no problems", got, err)
	}
	if runtime.GOOS == "windows" && got.Free <= 0 {
		t.Errorf("free space on the drive = %d, want a real number on Windows", got.Free)
	}

	// 空文件夹，只放着 Windows 自己塞进去的 desktop.ini。
	tidy := filepath.Join(f.home, "tidy")
	f.write(filepath.Join(tidy, "desktop.ini"), "[ViewState]")
	got, err = f.svc.CheckDataDir(tidy)
	if err != nil || !got.Empty || len(got.Problems) > 0 {
		t.Errorf("CheckDataDir(tidy) = %+v, %v; want it treated as empty", got, err)
	}

	// 有别的文件：能用，但界面要先提醒那里不是空的。
	busy := filepath.Join(f.home, "busy")
	f.write(filepath.Join(busy, "report.txt"), "draft")
	got, err = f.svc.CheckDataDir(busy)
	if err != nil || got.Empty || got.HasLibrary || len(got.Problems) > 0 {
		t.Errorf("CheckDataDir(busy) = %+v, %v; want a usable place that is not empty", got, err)
	}

	// 已经有一个库：报出里面有多少款游戏、多少份备份。
	other, err := store.Open(filepath.Join(f.home, "other"))
	if err != nil {
		t.Fatal(err)
	}
	racing, err := other.AddGame(store.Game{Name: "Sample Racing", Path: filepath.Join(f.home, "saves", "racing")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.AddGame(store.Game{Name: "Sample Puzzle", Path: filepath.Join(f.home, "saves", "puzzle")}); err != nil {
		t.Fatal(err)
	}
	snapDir, err := other.TempDirFor(racing)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.AddSnapshot(racing.ID, racing.Slots[0].ID, store.Snapshot{Hash: "x"}, snapDir); err != nil {
		t.Fatal(err)
	}
	got, err = f.svc.CheckDataDir(filepath.Join(f.home, "other"))
	if err != nil || !got.HasLibrary || got.Empty || len(got.Problems) > 0 {
		t.Errorf("CheckDataDir(other) = %+v, %v; want an existing library with no problems", got, err)
	}
	if got.GameCount != 2 || got.SnapshotCount != 1 {
		t.Errorf("counts = %d games, %d snapshots; want 2 and 1", got.GameCount, got.SnapshotCount)
	}

	// 那里有 snapshots 文件夹却没有索引：像是丢了一半的库，不往里写。
	stray := filepath.Join(f.home, "stray")
	f.write(filepath.Join(stray, "snapshots", "note.txt"), "left over")
	if got, err = f.svc.CheckDataDir(stray); err != nil || !hasProblem(got, "snapshots 文件夹") {
		t.Errorf("CheckDataDir(stray) = %+v, %v; want it refused", got, err)
	}

	// 那里的索引坏了。
	corrupt := filepath.Join(f.home, "corrupt")
	f.write(store.IndexPath(corrupt), "{not json")
	if got, err = f.svc.CheckDataDir(corrupt); err != nil || !hasProblem(got, "索引已经损坏") {
		t.Errorf("CheckDataDir(corrupt) = %+v, %v; want it refused", got, err)
	}
}

func TestChangeDataDirSwitchToAnExistingLibrary(t *testing.T) {
	f := newFixture(t)
	f.add(f.newSaveDir("Sample Quest", "v1"))
	old := f.svc.store.Root()

	// 另一个位置上已经有一个库，里面是别的游戏。
	target := filepath.Join(f.home, "elsewhere", "SaveHub")
	other, err := store.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.AddGame(store.Game{Name: "Sample Racing", Path: filepath.Join(f.home, "saves", "racing")}); err != nil {
		t.Fatal(err)
	}

	res, err := f.svc.ChangeDataDir(target, ModeSwitch)
	if err != nil {
		t.Fatalf("ChangeDataDir: %v", err)
	}
	if res.Moved || res.Warning != "" {
		t.Errorf("result = %+v, want a plain switch", res)
	}
	if f.svc.store.Root() != target || res.Storage.Root != target {
		t.Errorf("data dir = %q, want %q", f.svc.store.Root(), target)
	}
	games, err := f.svc.ListGames()
	if err != nil || len(games) != 1 || games[0].Name != "Sample Racing" {
		t.Errorf("ListGames = %+v, %v; want only the library that was already there", games, err)
	}

	// 位置记进了设置，下次启动直接用；界面上也不再标成默认位置。
	saved, err := config.Load(f.env.SettingsPath)
	if err != nil || saved.DataDir != target {
		t.Errorf("settings on disk = %+v, %v; want dataDir %q", saved, err, target)
	}
	if got := f.svc.GetSettings(); got.DataDir != target || got.DataDirIsDefault {
		t.Errorf("GetSettings() = %+v, want %q and not the default", got, target)
	}

	// 只是切过去，两边的文件都没动：旧库原地不动。
	if _, err := os.Stat(store.IndexPath(old)); err != nil {
		t.Errorf("the old library should be left as it was: %v", err)
	}
}

func TestChangeDataDirSwitchToStartFresh(t *testing.T) {
	f := newFixture(t)
	f.add(f.newSaveDir("Sample Quest", "v1"))
	old := f.svc.store.Root()

	// 文件夹还不存在：建出来，从空开始。原来的备份留在原处。
	target := filepath.Join(f.home, "elsewhere", "SaveHub")
	res, err := f.svc.ChangeDataDir(target, ModeSwitch)
	if err != nil {
		t.Fatalf("ChangeDataDir: %v", err)
	}
	if res.Moved || res.Storage.Count != 0 || f.svc.store.Root() != target {
		t.Errorf("result = %+v, data dir %q; want an empty library at %q", res, f.svc.store.Root(), target)
	}
	if games, err := f.svc.ListGames(); err != nil || len(games) != 0 {
		t.Errorf("ListGames = %+v, %v; want nothing in the new library", games, err)
	}
	if data, err := os.ReadFile(store.IndexPath(old)); err != nil || !strings.Contains(string(data), "Sample Quest") {
		t.Errorf("the old library should still hold its game: %v", err)
	}
}

func TestChangeDataDirMigrateMovesEverySnapshot(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	racing := f.add(f.newSaveDir("Sample Racing", "v1"))

	first := f.backup(quest)
	f.write(filepath.Join(quest.Path, "slot1.dat"), "v2")
	second := f.backup(quest) // 同一个插槽再备一次，前一份进留底
	third := f.backup(racing)
	old := f.svc.store.Root()

	target := filepath.Join(f.home, "elsewhere", "SaveHub")
	res, err := f.svc.ChangeDataDir(target, ModeMigrate)
	if err != nil {
		t.Fatalf("ChangeDataDir: %v", err)
	}
	if !res.Moved || res.Warning != "" {
		t.Errorf("result = %+v, want a clean move", res)
	}
	if f.svc.store.Root() != target {
		t.Errorf("data dir = %q, want %q", f.svc.store.Root(), target)
	}

	// 每一份快照的文件夹和元数据都成对到了新位置（在各自游戏的文件夹里），索引也在。
	for _, id := range []string{first.SnapshotID, second.SnapshotID, third.SnapshotID} {
		owner := f.owner(id)
		for _, p := range []string{store.SnapshotPath(target, owner, id), store.MetaPath(target, owner, id)} {
			if _, err := os.Stat(p); err != nil {
				t.Errorf("%s should have been moved: %v", p, err)
			}
		}
	}
	if _, err := os.Stat(store.IndexPath(target)); err != nil {
		t.Errorf("the index should have been moved: %v", err)
	}

	// 旧位置里的索引和快照删掉了，别的没动。
	if _, err := os.Stat(store.IndexPath(old)); !os.IsNotExist(err) {
		t.Errorf("the old index should be gone, stat err = %v", err)
	}
	if _, err := os.Stat(store.SnapshotsPath(old)); !os.IsNotExist(err) {
		t.Errorf("the old snapshots should be gone, stat err = %v", err)
	}

	// 搬过去的每一份都能用：不标丢失，恢复得出来。
	games, err := f.svc.ListGames()
	if err != nil || len(games) != 2 {
		t.Fatalf("ListGames = %+v, %v", games, err)
	}
	for _, g := range games {
		for _, snap := range g.Snapshots {
			if snap.Missing {
				t.Errorf("%s in %s is marked missing after the move", snap.ID, g.Name)
			}
		}
	}
	if got := len(games[0].Snapshots) + len(games[1].Snapshots); got != 3 {
		t.Errorf("snapshots after the move = %d, want 3", got)
	}
	if _, err := f.svc.Restore(quest.ID, first.SnapshotID); err != nil {
		t.Fatalf("Restore from the new location: %v", err)
	}
	if got := f.read(filepath.Join(quest.Path, "slot1.dat")); got != "v1" {
		t.Errorf("restored save = %q, want the first backup", got)
	}
	if saved, _ := config.Load(f.env.SettingsPath); saved.DataDir != target {
		t.Errorf("settings on disk = %+v, want dataDir %q", saved, target)
	}
}

func TestChangeDataDirMigrateLeavesNothingBehindWhenItFails(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	f.backup(quest)
	f.write(filepath.Join(quest.Path, "slot1.dat"), "v2")
	f.backup(quest)
	old := f.svc.store.Root()

	// 把索引里第二份快照的校验值改坏：第一份复制得过去，第二份对不上。
	index := store.IndexPath(old)
	data, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	var lib store.Library
	if err := json.Unmarshal(data, &lib); err != nil {
		t.Fatal(err)
	}
	lib.Games[0].Snapshots[1].Hash = "tampered"
	data, _ = json.Marshal(&lib)
	f.write(index, string(data))
	reloaded, err := store.Open(old)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.store.Adopt(reloaded)

	target := filepath.Join(f.home, "elsewhere", "SaveHub")
	res, err := f.svc.ChangeDataDir(target, ModeMigrate)
	if err == nil || !strings.Contains(err.Error(), "校验对不上") {
		t.Fatalf("ChangeDataDir error = %v, want the verification to fail", err)
	}
	if res.Moved {
		t.Error("a failed move must not report itself as moved")
	}

	// 新位置里不该留下半搬的库。
	if left, err := os.ReadDir(store.SnapshotsPath(target)); err != nil || len(left) != 0 {
		t.Errorf("files left in the new location = %v, %v; want none", left, err)
	}
	if _, err := os.Stat(store.IndexPath(target)); !os.IsNotExist(err) {
		t.Errorf("no index should be left in the new location, stat err = %v", err)
	}

	// 旧库照常可用，设置也没变。
	if f.svc.store.Root() != old {
		t.Errorf("data dir = %q, want it unchanged at %q", f.svc.store.Root(), old)
	}
	games, err := f.svc.ListGames()
	if err != nil || len(games) != 1 || len(games[0].Snapshots) != 2 {
		t.Errorf("ListGames = %+v, %v; want the game with both snapshots", games, err)
	}
	for _, snap := range games[0].Snapshots {
		if snap.Missing {
			t.Errorf("%s is marked missing although nothing was deleted", snap.ID)
		}
	}
	if saved, _ := config.Load(f.env.SettingsPath); saved.DataDir != "" {
		t.Errorf("settings on disk = %+v, want the data dir untouched", saved)
	}
}

func TestChangeDataDirRefusesAnExistingLibraryWhenMoving(t *testing.T) {
	f := newFixture(t)
	g := f.add(f.newSaveDir("Sample Quest", "v1"))
	f.backup(g)
	old := f.svc.store.Root()

	// 新位置上已经有别的游戏的一个库。
	target := filepath.Join(f.home, "elsewhere", "SaveHub")
	other, err := store.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.AddGame(store.Game{Name: "Sample Puzzle", Path: filepath.Join(f.home, "saves", "puzzle")}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ChangeDataDir(target, ModeMigrate); err == nil || !strings.Contains(err.Error(), "已经有一个存档库") {
		t.Fatalf("ChangeDataDir error = %v, want it to refuse", err)
	}
	if f.svc.store.Root() != old {
		t.Error("the data dir should not have changed")
	}
	if left, err := os.ReadDir(store.SnapshotsPath(target)); err != nil || len(left) != 0 {
		t.Errorf("files in the target = %v, %v; want none", left, err)
	}
}

func TestChangeDataDirOnlyRunsWhenNothingElseIsGoingOn(t *testing.T) {
	f := newFixture(t)
	g := f.add(f.newSaveDir("Sample Quest", "v1"))
	target := filepath.Join(f.home, "elsewhere", "SaveHub")

	// 有备份或恢复还没结束。
	if err := f.svc.beginOp(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ChangeDataDir(target, ModeSwitch); err == nil || !strings.Contains(err.Error(), "还没结束") {
		t.Errorf("ChangeDataDir error = %v, want it to wait for the running operation", err)
	}
	f.svc.endOp()

	// 正在换位置：不接备份，也不接第二次更换。
	if err := f.svc.beginChange(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Backup(g.ID, g.Slots[0].ID); err == nil {
		t.Error("Backup should be refused while the data dir is being changed")
	}
	if _, err := f.svc.ChangeDataDir(target, ModeSwitch); err == nil {
		t.Error("a second change should be refused while one is running")
	}
	f.svc.endChange()

	// 位置是启动时指定的，或者设置存不下来：都不换。
	f.svc.env.DataDirFixed = true
	if _, err := f.svc.ChangeDataDir(target, ModeSwitch); err == nil {
		t.Error("a data dir fixed by the environment should not be changeable")
	}
	f.svc.env.DataDirFixed, f.svc.env.SettingsWritable = false, false
	if _, err := f.svc.ChangeDataDir(target, ModeSwitch); err == nil {
		t.Error("without a place to save the setting the data dir should not change")
	}
	f.svc.env.SettingsWritable = true

	// 目标位置不合格：报出原因，什么都不动。
	if _, err := f.svc.ChangeDataDir(f.home, ModeSwitch); err == nil || !strings.Contains(err.Error(), "存档目录") {
		t.Errorf("ChangeDataDir(home) error = %v, want the problems from the check", err)
	}
	if _, err := f.svc.ChangeDataDir(target, "teleport"); err == nil {
		t.Error("an unknown mode should be refused")
	}
	if f.svc.store.Root() != filepath.Join(f.home, "savehub-data") {
		t.Error("the data dir should not have changed")
	}

	// 现在可以了。
	if _, err := f.svc.ChangeDataDir(target, ModeSwitch); err != nil {
		t.Fatalf("ChangeDataDir: %v", err)
	}
}

func TestBrokenStorageCanBePointedSomewhereElse(t *testing.T) {
	home := t.TempDir()
	svc := New(store.Broken(errors.New("存档库索引已损坏")), scan.Roots{Home: home}, Env{
		SettingsPath:     filepath.Join(home, "settings.json"),
		SettingsWritable: true,
	})
	target := filepath.Join(home, "elsewhere")

	// 现在的库打不开，搬不了；但可以直接切到新位置。
	if _, err := svc.ChangeDataDir(target, ModeMigrate); err == nil || !strings.Contains(err.Error(), "没法搬") {
		t.Errorf("ChangeDataDir(migrate) error = %v, want it to say it cannot move", err)
	}
	if _, err := svc.ChangeDataDir(target, ModeSwitch); err != nil {
		t.Fatalf("ChangeDataDir(switch): %v", err)
	}
	if games, err := svc.ListGames(); err != nil || len(games) != 0 {
		t.Errorf("ListGames = %+v, %v; want a working, empty library", games, err)
	}
	if got := svc.GetSettings(); got.DataDir != target || got.StorageError != "" {
		t.Errorf("GetSettings() = %+v, want %q and no storage error", got, target)
	}
}

func TestPickDataDirStartsOnTheCurrentDrive(t *testing.T) {
	f := newFixture(t)
	var gotTitle, gotDir string
	f.svc.SetFolderPicker(func(title, startDir string) (string, error) {
		gotTitle, gotDir = title, startDir
		return "", nil
	})
	if _, err := f.svc.PickDataDir(); err != nil {
		t.Fatal(err)
	}
	if gotTitle != "选择备份的存放位置" {
		t.Errorf("dialog title = %q", gotTitle)
	}
	if want := filepath.VolumeName(f.svc.store.Root()) + string(filepath.Separator); gotDir != want {
		t.Errorf("dialog starts in %q, want the root of the current drive %q", gotDir, want)
	}
}
