package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/config"
)

// 「游戏位置」：集中放游戏文件夹的地方，SaveHub 只认不搬。

// 设置的各条拒绝理由；合法时记进设置文件，概况里报得出路径。
func TestSetGamesDirRules(t *testing.T) {
	f := newFixture(t)
	games := filepath.Join(f.home, "games")

	if _, err := f.svc.SetGamesDir("relative/path"); err == nil || !strings.Contains(err.Error(), "完整的路径") {
		t.Errorf("relative games dir: err = %v", err)
	}
	if _, err := f.svc.SetGamesDir(filepath.VolumeName(f.home) + `\`); err == nil || !strings.Contains(err.Error(), "盘符根目录") {
		t.Errorf("drive root games dir: err = %v", err)
	}
	if _, err := f.svc.SetGamesDir(f.roots.Documents); err == nil || !strings.Contains(err.Error(), "系统的文件夹") {
		t.Errorf("system games dir: err = %v", err)
	}
	if _, err := f.svc.SetGamesDir(f.svc.store.Root()); err == nil || !strings.Contains(err.Error(), "互相包含") {
		t.Errorf("games dir on the data dir: err = %v", err)
	}
	if _, err := f.svc.SetGamesDir(filepath.Join(f.svc.store.Root(), "inner")); err == nil || !strings.Contains(err.Error(), "互相包含") {
		t.Errorf("games dir inside the data dir: err = %v", err)
	}
	// 添加过的存放位置也一样，反过来存放位置也不能挑进游戏位置里。
	extra := filepath.Join(f.home, "elsewhere", "GameSaves")
	f.addLocation(extra)
	if _, err := f.svc.SetGamesDir(extra); err == nil || !strings.Contains(err.Error(), "互相包含") {
		t.Errorf("games dir on a location: err = %v", err)
	}
	afile := filepath.Join(f.home, "afile")
	f.write(afile, "x")
	if _, err := f.svc.SetGamesDir(afile); err == nil || !strings.Contains(err.Error(), "不是文件夹") {
		t.Errorf("a file as games dir: err = %v", err)
	}

	// 合法的文件夹：设置成功、记进设置文件、概况里报得出路径。
	f.write(filepath.Join(games, "keep.txt"), "x") // 文件夹得先存在，概况才不算「打不开」
	view, err := f.svc.SetGamesDir(games)
	if err != nil {
		t.Fatal(err)
	}
	if view.Path != filepath.Clean(games) || view.Missing || view.Games != 0 {
		t.Errorf("view = %+v", view)
	}
	if s, _ := config.Load(f.env.SettingsPath); s.GamesDir != filepath.Clean(games) {
		t.Errorf("settings.GamesDir = %q", s.GamesDir)
	}
	// 传空串是取消设置。
	if view, err := f.svc.SetGamesDir(""); err != nil || view.Path != "" {
		t.Errorf("clearing: view = %+v, err = %v", view, err)
	}
	if s, _ := config.Load(f.env.SettingsPath); s.GamesDir != "" {
		t.Errorf("settings.GamesDir after clearing = %q", s.GamesDir)
	}
}

// 嗅探时认出游戏位置里的游戏：是游戏的文件夹加进列表（安装目录就是它自己），
// 不是游戏的文件夹跳过，「从列表移除」过的不加回来；概况里的游戏数对得上。
func TestRefreshPicksUpGamesFromTheGamesDir(t *testing.T) {
	f := newFixture(t)
	games := filepath.Join(f.home, "games")
	if _, err := f.svc.SetGamesDir(games); err != nil {
		t.Fatal(err)
	}
	cool := f.unityGameFolder("CoolGame", "Studio", "Cool Game")
	tool := filepath.Join(games, "SomeTool") // 只有卸载程序的文件夹，不算游戏
	f.write(filepath.Join(tool, "unins000.exe"), "exe")

	res, err := f.svc.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 1 {
		t.Fatalf("refresh added %d, want just CoolGame", res.Added)
	}
	games_ := func() []GameView {
		list, err := f.svc.ListGames()
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	var found bool
	for _, g := range games_() {
		if g.Name == "CoolGame" {
			found = true
			if g.InstallDir != cool || g.InstallState != InstallYes {
				t.Errorf("CoolGame: install %q state %q", g.InstallDir, g.InstallState)
			}
		}
		if g.Name == "SomeTool" {
			t.Error("the tool folder must not be listed")
		}
	}
	if !found {
		t.Fatal("CoolGame is not listed")
	}
	if view := f.svc.GetSettings().GamesDir; view.Path != filepath.Clean(games) || view.Missing || view.Games != 1 {
		t.Errorf("games dir view = %+v, want one game", view)
	}

	// 再放一款进来，下次嗅探认出来；「从列表移除」过的不再加回来。
	f.unityGameFolder("RemovedGame", "Studio", "Removed Game")
	if res, err := f.svc.Refresh(); err != nil || res.Added != 1 {
		t.Fatalf("second refresh = %+v, %v; want one new game", res, err)
	}
	var removedID string
	for _, g := range games_() {
		if g.Name == "RemovedGame" {
			removedID = g.ID
		}
	}
	if removedID == "" {
		t.Fatal("RemovedGame is not listed")
	}
	if err := f.svc.RemoveGame(removedID, false); err != nil {
		t.Fatal(err)
	}
	if res, err := f.svc.Refresh(); err != nil || res.Added != 0 {
		t.Fatalf("third refresh = %+v, %v; want nothing new", res, err)
	}
	for _, g := range games_() {
		if g.Name == "RemovedGame" {
			t.Error("a removed game came back from the games dir")
		}
	}
	if view := f.svc.GetSettings().GamesDir; view.Games != 1 {
		t.Errorf("games dir view = %+v, want one game after the removal", view)
	}

	// 文件夹整个不见了（盘没插上）：概况里标出来，不报错。
	if err := os.RemoveAll(games); err != nil {
		t.Fatal(err)
	}
	if view := f.svc.GetSettings().GamesDir; !view.Missing {
		t.Errorf("games dir view after removal = %+v, want missing", view)
	}
}
