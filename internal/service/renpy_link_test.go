package service

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/scan"
)

// 游戏装在任意磁盘上的 Ren'Py 目录：先按存档目录认出游戏，刷新发现安装目录后
// 自动条目应换成游戏目录名、能启动，并且不出现第二条重复条目。
func TestRefreshLinksRenpyInstall(t *testing.T) {
	cases := []struct {
		name     string
		userName string
		wantName string
		wantEdit bool
	}{
		{name: "自动条目换成游戏目录名", wantName: "SampleGame"},
		{name: "用户改过的名字保留", userName: "我的游戏", wantName: "我的游戏", wantEdit: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			install := filepath.Join(f.home, "Games", "SampleGame")
			f.write(filepath.Join(install, "renpy", "bootstrap.py"), "# renpy")
			f.write(filepath.Join(install, "SampleGame.exe"), "x")
			f.write(filepath.Join(install, "game", "saves", "1-1-LT1.save"), "save")
			appdata := filepath.Join(f.roots.Roaming, "RenPy", "samplegame-steam")
			f.write(filepath.Join(appdata, "persistent"), "persist")
			f.write(filepath.Join(appdata, "1-1-LT1.save"), "save")

			if _, err := f.svc.Refresh(); err != nil {
				t.Fatal(err)
			}
			old := f.byName("samplegame-steam")
			if old.InstallDir != "" || old.CanLaunch {
				t.Fatalf("before linking: installDir=%q canLaunch=%v, want unlinked", old.InstallDir, old.CanLaunch)
			}
			if tc.userName != "" {
				if err := f.svc.RenameGame(old.ID, tc.userName); err != nil {
					t.Fatal(err)
				}
			}

			f.svc.guessDirs = func() []scan.DirGuess {
				return []scan.DirGuess{{Key: scan.NormName(filepath.Base(install)), Path: install}}
			}
			if _, err := f.svc.Refresh(); err != nil {
				t.Fatal(err)
			}

			games, err := f.svc.ListGames()
			if err != nil {
				t.Fatal(err)
			}
			if len(games) != 1 {
				t.Fatalf("games = %d %+v, want 1 logged entry without a duplicate", len(games), games)
			}
			g := f.get(old.ID)
			if g.Name != tc.wantName {
				t.Errorf("Name = %q, want %q", g.Name, tc.wantName)
			}
			if g.NameEdited != tc.wantEdit {
				t.Errorf("NameEdited = %v, want %v", g.NameEdited, tc.wantEdit)
			}
			if g.Path != appdata {
				t.Errorf("Path = %q, want the AppData save directory %q", g.Path, appdata)
			}
			if g.InstallDir != install || !g.CanLaunch || g.Kind != "renpy" {
				t.Errorf("linked game = installDir %q, canLaunch %v, kind %q; want install dir, launchable, renpy", g.InstallDir, g.CanLaunch, g.Kind)
			}
			stored, ok := f.svc.store.Library().Find(old.ID)
			if !ok || !slices.Contains(stored.InstallExes, "samplegame.exe") {
				t.Errorf("stored InstallExes = %v, want samplegame.exe", stored.InstallExes)
			}
		})
	}
}
