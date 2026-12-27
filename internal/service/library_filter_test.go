package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 只有引擎日志/缓存的自动候选不显示；有真实存档、Steam/预设/网游名单，
// 或者带真实主程序的安装目录的才留下。
func TestRefreshHidesEngineOnlyAndNonGameDirs(t *testing.T) {
	f := newFixture(t)
	// 弱候选：只有日志/配置，没有存档也没有游戏身份。
	f.write(filepath.Join(f.roots.Local, "WeakUnreal", "Saved", "Logs", "WeakUnreal.log"), "log")
	f.write(filepath.Join(f.roots.Local, "WeakUnreal", "Saved", "Config", "Windows", "GameUserSettings.ini"), "cfg")
	f.write(filepath.Join(f.roots.LocalLow, "WeakStudio", "WeakGame", "Player.log"), "log")
	// 明确的非游戏。
	f.write(filepath.Join(f.roots.Local, "CrashReportClient", "Saved", "Logs", "CrashReportClient.log"), "log")
	f.write(filepath.Join(f.roots.LocalLow, "Pavo Studio", "Live2DViewerEX", "Player.log"), "log")
	f.write(filepath.Join(f.roots.LocalLow, "Pavo Studio", "Live2DViewerEX Control Panel", "Player.log"), "log")
	// 有真实存档的普通 Unity 游戏。
	f.write(filepath.Join(f.roots.LocalLow, "GoodStudio", "GoodGame", "Player.log"), "log")
	f.write(filepath.Join(f.roots.LocalLow, "GoodStudio", "GoodGame", "slot1.dat"), "v1")
	// 已知网游：没有本地存档也要保留。
	f.write(filepath.Join(f.roots.LocalLow, "24Entertainment", "Naraka", "Player.log"), "log")
	// 没有存档、但安装目录里有真实程序：靠安装目录确认。
	install := filepath.Join(f.home, "install", "Massage Shop")
	f.write(filepath.Join(install, "MassageShop.exe"), "fake exe")
	f.write(filepath.Join(f.roots.LocalLow, "WAKUWAKU", "Massage Shop", "Player.log"), "log")
	f.svc.guessDirs = func() []scan.DirGuess {
		return []scan.DirGuess{{Key: scan.NormName("Massage Shop"), Path: install}}
	}

	res, err := f.svc.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	games, err := f.svc.ListGames()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, g := range games {
		names = append(names, g.Name)
	}
	want := []string{"GoodGame", "Massage Shop", "Naraka"}
	if res.Added != len(want) || len(names) != len(want) {
		t.Fatalf("added %d, games %v, want %v", res.Added, names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("games = %v, want %v", names, want)
			break
		}
	}
}

// 同名（忽略下划线/空格）的自动候选只保留有真实存档的那条；
// 两个都有存档时为了不藏存档，都保留。已知网游的两份纯缓存目录只留一份。
func TestRefreshDedupesSameNameCandidates(t *testing.T) {
	f := newFixture(t)
	darkBase := filepath.Join(f.roots.LocalLow, "G-lair")
	f.write(filepath.Join(darkBase, "Dark Land Chronicle The Fallen Elf", "Player.log"), "log")
	f.write(filepath.Join(darkBase, "Dark Land Chronicle_ The Fallen Elf", "Player.log"), "log")
	f.write(filepath.Join(darkBase, "Dark Land Chronicle_ The Fallen Elf", "slot1.dat"), "save")
	f.write(filepath.Join(f.roots.Local, "Kagura_Survivors", "Saved", "SaveGames", "steam_autocloud.vdf"), "vdf")
	f.write(filepath.Join(f.roots.Local, "KaguraSurvivors", "Saved", "SaveGames", "KaguraSlot.sav"), "save")
	// 同一个网游名的两份纯日志目录：网游名单让它俩都通过准入，去重后只留一份。
	f.write(filepath.Join(f.roots.LocalLow, "VendorA", "Naraka", "Player.log"), "log")
	f.write(filepath.Join(f.roots.LocalLow, "VendorB", "Naraka", "Player.log"), "log")

	res, err := f.svc.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 3 {
		t.Fatalf("added %d, want 3 (one Dark Land, one Kagura, one Naraka)", res.Added)
	}
	games, err := f.svc.ListGames()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string][]GameView{}
	for _, g := range games {
		byName[g.Name] = append(byName[g.Name], g)
	}
	if len(byName["Dark Land Chronicle_ The Fallen Elf"]) != 1 || len(byName["Dark Land Chronicle The Fallen Elf"]) != 0 {
		t.Errorf("Dark Land entries = %v", byName)
	}
	if len(byName["KaguraSurvivors"]) != 1 || len(byName["Kagura_Survivors"]) != 0 {
		t.Errorf("Kagura entries = %v", byName)
	}
	if len(byName["Naraka"]) != 1 {
		t.Errorf("Naraka entries = %d, want 1", len(byName["Naraka"]))
	}
}

func TestRefreshKeepsBothSaveBearingSameNameCandidates(t *testing.T) {
	f := newFixture(t)
	for _, vendor := range []string{"VendorA", "VendorB"} {
		dir := filepath.Join(f.roots.LocalLow, vendor, "SameGame")
		f.write(filepath.Join(dir, "Player.log"), "log")
		f.write(filepath.Join(dir, "slot1.dat"), "save")
	}
	res, err := f.svc.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 2 {
		t.Fatalf("added %d, want 2 (both have real saves)", res.Added)
	}
	if games, _ := f.svc.ListGames(); len(games) != 2 {
		t.Errorf("same-name entries with real saves: got %d, want both kept", len(games))
	}
}

// 刷新时清掉旧的自动弱条目、非游戏和重复项；手动、快照、自定义分类和强身份条目不动。
func TestRefreshCleansOldAutoEntriesAndKeepsProtected(t *testing.T) {
	f := newFixture(t)
	addAuto := func(name, rel string, mutate func(*store.Game)) store.Game {
		t.Helper()
		path := filepath.Join(f.home, filepath.FromSlash(rel))
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		f.write(filepath.Join(path, "Player.log"), "log")
		g := store.Game{
			Name:        name,
			Path:        path,
			Source:      store.SourceAuto,
			Trusted:     true,
			ExeNames:    []string{},
			InstallExes: []string{},
			Categories:  []string{},
			Snapshots:   []store.Snapshot{},
			Slots:       store.DefaultSlots(),
		}
		if mutate != nil {
			mutate(&g)
		}
		added, err := f.svc.store.AddGame(g)
		if err != nil {
			t.Fatal(err)
		}
		return added
	}

	// 旧条目：Unreal Saved 只有日志/配置，加上被误认的安装器目录。
	badInstall := filepath.Join(f.home, "InstallShield Installation Information", "{6EE02C78-E908-493B-B1A6-D64AFC53002F}")
	f.write(filepath.Join(badInstall, "setup.exe"), "setup")
	f.write(filepath.Join(badInstall, "SdkSetup.exe"), "setup")
	b1 := addAuto("b1", "Local/b1/Saved", func(g *store.Game) { g.InstallDir = badInstall })
	crash := addAuto("CrashReportClient", "Local/CrashReportClient/Saved", nil)
	live2d := addAuto("Live2DViewerEX", "LocalLow/Pavo Studio/Live2DViewerEX", func(g *store.Game) {
		g.SteamAppID = "616720"
	})
	weak := addAuto("LogOnly", "LocalLow/Studio/LogOnly", nil)

	// 受保护条目：手动添加、已有快照、已有分类，不能删。
	manual := addAuto("ManualGame", "LocalLow/Studio/ManualGame", func(g *store.Game) {
		g.Source = store.SourceManual
	})
	snap := addAuto("SnapGame", "LocalLow/Studio/SnapGame", func(g *store.Game) {
		g.Snapshots = []store.Snapshot{{ID: "snap-1"}}
	})
	cat := addAuto("CatGame", "LocalLow/Studio/CatGame", func(g *store.Game) {
		g.Categories = []string{"测试"}
	})
	// 有真实程序安装目录的强身份条目，即使当前没存档也保留。
	install := filepath.Join(f.home, "install", "InstalledGame")
	f.write(filepath.Join(install, "InstalledGame.exe"), "fake exe")
	installed := addAuto("InstalledGame", "LocalLow/Studio/InstalledGame", func(g *store.Game) {
		g.InstallDir = install
	})

	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	lib := f.svc.store.Library()
	for _, tc := range []struct {
		name string
		id   string
		want bool
	}{
		{"b1", b1.ID, false},
		{"CrashReportClient", crash.ID, false},
		{"Live2DViewerEX", live2d.ID, false},
		{"LogOnly", weak.ID, false},
		{"ManualGame", manual.ID, true},
		{"SnapGame", snap.ID, true},
		{"CatGame", cat.ID, true},
		{"InstalledGame", installed.ID, true},
	} {
		_, found := lib.Find(tc.id)
		if found != tc.want {
			t.Errorf("%s: still present = %v, want %v", tc.name, found, tc.want)
		}
	}
	if len(lib.Ignored) != 0 {
		t.Errorf("cleanup should not add removed paths to the ignore list: %v", lib.Ignored)
	}
}

func TestRefreshCleansOldDuplicateAutoEntries(t *testing.T) {
	f := newFixture(t)
	for _, vendor := range []string{"VendorA", "VendorB"} {
		dir := filepath.Join(f.roots.LocalLow, vendor, "Naraka")
		f.write(filepath.Join(dir, "Player.log"), "log")
		if _, err := f.svc.store.AddGame(store.Game{
			Name:        "Naraka",
			Path:        dir,
			Source:      store.SourceAuto,
			Trusted:     true,
			ExeNames:    []string{},
			InstallExes: []string{},
			Categories:  []string{},
			Snapshots:   []store.Snapshot{},
			Slots:       store.DefaultSlots(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := f.svc.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 0 {
		t.Errorf("refresh added %d, want 0 (both entries already existed)", res.Added)
	}
	count := 0
	for _, g := range f.svc.store.Library().Games {
		if g.Name == "Naraka" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("Naraka entries = %d, want 1 after old duplicate cleanup", count)
	}
}

func TestGuessInstallDirShortNameNeedsExactMatch(t *testing.T) {
	guid := `C:\Program Files (x86)\InstallShield Installation Information\{6EE02C78-E908-493B-B1A6-D64AFC53002F}`
	guesses := []scan.DirGuess{{Key: scan.NormName(filepath.Base(guid)), Path: guid}}
	if got := guessInstallDir("b1", guesses); got != "" {
		t.Errorf("guessInstallDir(b1) = %q, a short name must not match inside a GUID", got)
	}
	exact := `D:\b1`
	if got := guessInstallDir("b1", []scan.DirGuess{{Key: "b1", Path: exact}}); got != exact {
		t.Errorf("guessInstallDir(b1 exact) = %q, want %q", got, exact)
	}
	longInstall := `D:\MassageShopV1.9`
	if got := guessInstallDir("Massage Shop", []scan.DirGuess{{Key: scan.NormName("MassageShopV1.9"), Path: longInstall}}); got != longInstall {
		t.Errorf("guessInstallDir(Massage Shop) = %q, want the unique containing dir %q", got, longInstall)
	}
}

func TestValidInstallDirRejectsInstallerCaches(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "InstallShield Installation Information", "{6EE02C78-E908-493B-B1A6-D64AFC53002F}")
	for _, name := range []string{"setup.exe", "SdkSetup.exe", "unins000.exe"} {
		if err := os.MkdirAll(bad, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bad, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if validInstallDir(bad) {
		t.Errorf("validInstallDir(%q) = true, want false for an installer cache", bad)
	}
	good := t.TempDir()
	if err := os.WriteFile(filepath.Join(good, "Game.exe"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !validInstallDir(good) {
		t.Errorf("validInstallDir(%q) = false, want true for a dir with a real exe", good)
	}
}
