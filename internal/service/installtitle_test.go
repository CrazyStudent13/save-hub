package service

import (
	"path/filepath"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

func TestInstallFolderTitle(t *testing.T) {
	cases := []struct {
		name       string
		installDir string
		want       string
	}{
		{"启动子目录取上一级", filepath.Join("D:", "Games", "[PC]示例中文游戏Ver1.05", "游戏启动在这里面"), "示例中文游戏"},
		{"去掉方括号标签", filepath.Join("D:", "Games", "[PC]示例游戏"), "示例游戏"},
		{"去掉多个标签", filepath.Join("D:", "Games", "【PC硬盘】『汉化组』测试游戏"), "测试游戏"},
		{"直接中文目录", filepath.Join("D:", "Games", "示例游戏"), "示例游戏"},
		{"中英文混合标题", filepath.Join("D:", "Games", "[PC]示例游戏-SampleGame"), "示例游戏-SampleGame"},
		{"启动子目录的上级是中文", filepath.Join("D:", "Games", "中文游戏", "bin"), "中文游戏"},
		{"英文安装目录不取", filepath.Join("E:", "steam", "steamapps", "common", "Some English Game"), ""},
		{"英文子目录不借上级中文名", filepath.Join("D:", "Games", "[PC]中文游戏V1.9", "MassageShop"), ""},
		{"带假名的不当中文标题", filepath.Join("D:", "Games", "[PC]テストゲーム"), ""},
		{"空目录", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := installFolderTitle(tc.installDir); got != tc.want {
				t.Errorf("installFolderTitle(%q) = %q, want %q", tc.installDir, got, tc.want)
			}
		})
	}
}

func TestGameLocalizedNamesFromInstallFolder(t *testing.T) {
	install := filepath.Join(t.TempDir(), "[PC]示例中文游戏Ver1.05", "游戏启动在这里面")
	g := store.Game{Name: "Some English Name", InstallDir: install}
	got := gameLocalizedNames(g)
	if got["schinese"] != "示例中文游戏" {
		t.Errorf("schinese = %q, want 示例中文游戏", got["schinese"])
	}
	if _, ok := got["english"]; ok {
		t.Error("english title should stay absent and fall back to the scanned name")
	}
	if _, ok := got["tchinese"]; ok {
		t.Error("a simplified Chinese folder title should not claim to be a traditional Chinese title")
	}

	// 已经有 Steam 的简体中文标题时不覆盖。
	steamTitle := store.Game{Name: g.Name, InstallDir: install, LocalizedNames: map[string]string{"schinese": "官方中文名"}}
	if got := gameLocalizedNames(steamTitle); got["schinese"] != "官方中文名" {
		t.Errorf("schinese = %q, the existing Steam title should win", got["schinese"])
	}

	// 用户改过名的不再补中文标题。
	edited := store.Game{Name: g.Name, InstallDir: install, NameEdited: true}
	if got := gameLocalizedNames(edited); got["schinese"] != "" {
		t.Errorf("schinese = %q, a user-edited name must stay as it is", got["schinese"])
	}

	// 名字本身已经带中文的不再补。
	chineseName := store.Game{Name: "已有中文名", InstallDir: install}
	if got := gameLocalizedNames(chineseName); got["schinese"] != "" {
		t.Errorf("schinese = %q, a Chinese scanned name needs no folder title", got["schinese"])
	}

	// 英文安装目录没有中文标题可补。
	englishDir := store.Game{Name: "Some Game", InstallDir: filepath.Join("E:", "Games", "Some Game")}
	if got := gameLocalizedNames(englishDir); got["schinese"] != "" {
		t.Errorf("schinese = %q, want none for an English install directory", got["schinese"])
	}
}

func TestListGamesAddsChineseTitleFromInstallFolder(t *testing.T) {
	f := newFixture(t)
	install := filepath.Join(f.home, "Games", "[PC]示例中文游戏Ver1.05", "游戏启动在这里面")
	saveDir := f.newSaveDir("Some English Name", "slot")
	g, err := f.svc.store.AddGame(store.Game{
		Name:       "Some English Name",
		Path:       saveDir,
		InstallDir: install,
		Source:     store.SourceManual,
		Slots:      store.DefaultSlots(),
	})
	if err != nil {
		t.Fatal(err)
	}
	games, err := f.svc.ListGames()
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range games {
		if got.ID != g.ID {
			continue
		}
		if got.Name != "Some English Name" || got.LocalizedNames["schinese"] != "示例中文游戏" {
			t.Errorf("Name = %q, schinese = %q; want the scanned name plus the Chinese title from the install folder", got.Name, got.LocalizedNames["schinese"])
		}
		return
	}
	t.Fatalf("game %s not returned by ListGames", g.ID)
}
