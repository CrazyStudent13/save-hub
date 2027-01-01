package scan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPlatformFromInstallDir(t *testing.T) {
	cases := []struct {
		dir  string
		want string
	}{
		{`C:\SteamLibrary\steamapps\common\Hollow Knight`, PlatformSteam},
		{`D:/Epic Games/Fortnite`, PlatformEpic},
		{`C:\Program Files (x86)\GOG Galaxy\Games\Witcher 3`, PlatformGOG},
		{`C:\GOG Games\Witcher 3`, PlatformGOG},
		{`D:\EA Games\A Way Out`, PlatformEA},
		{`D:\Origin Games\The Sims 4`, PlatformEA},
		{`C:\Program Files (x86)\Ubisoft\Ubisoft Game Launcher\games\Assassin`, PlatformUbisoft},
		{`D:\Ubisoft\Games\Far Cry 6`, PlatformUbisoft},
		{`C:\XboxGames\Forza`, PlatformXbox},
		{`C:\Program Files (x86)\Battle.net\Overwatch`, PlatformBattleNet},
		{`D:\WeGameApps\rail_apps\DeltaForce(2001918)`, PlatformWeGame},
		{`C:\Program Files\WeGame\games\Delta Action`, PlatformWeGame},
		{`C:\Program Files (x86)\Tencent\WeGame\rail_apps\Game`, PlatformWeGame},
		{`C:\Program Files\Rockstar Games\Grand Theft Auto V`, PlatformRockstar},
		{`C:\Program Files\HoYoPlay\games\Genshin Impact game`, PlatformHoYoPlay},
		{`D:\miHoYo Launcher\games\Genshin Impact`, PlatformHoYoPlay},
		{`C:\Program Files\Amazon Games\Library\New World`, PlatformAmazon},
		{`C:\Users\player\AppData\Local\itch\apps\SomeGame`, PlatformItch},
		{`C:\Program Files (x86)\Bethesda.net Launcher\games\Doom`, PlatformBethesda},
		{`C:\Riot Games\League of Legends`, PlatformRiot},
		{`D:\Games\WeGame\Other`, ""},
		{`I:\Hgame\SomeGame`, ""},
		{`C:\Games\steamapps\notcommon\SomeGame`, ""},
		{`C:\Games\MyEpic GamesCopy\SomeGame`, ""},
		{``, ""},
	}
	for _, tc := range cases {
		if got := PlatformFromInstallDir(tc.dir); got != tc.want {
			t.Errorf("PlatformFromInstallDir(%q) = %q, want %q", tc.dir, got, tc.want)
		}
	}
}

func TestScanAttachesEpicManifest(t *testing.T) {
	f := fake(t)
	f.put("Local/EpicExample/Saved/SaveGames/a.sav")
	install := f.at("Games/EpicExample")
	f.mkdir("Games/EpicExample")
	manifestDir := f.at("EpicManifests")
	f.mkdir("EpicManifests")
	data, err := json.Marshal(map[string]string{
		"DisplayName":     "EpicExample",
		"InstallLocation": install,
	})
	if err != nil {
		t.Fatal(err)
	}
	// 前面放一个 BOM，模拟实际清单文件。
	if err := os.WriteFile(filepath.Join(manifestDir, "epic-example.item"), append([]byte("\xef\xbb\xbf"), data...), 0o644); err != nil {
		t.Fatal(err)
	}

	roots := f.roots()
	roots.EpicManifests = manifestDir
	c := f.find(Scan(roots), "Local/EpicExample/Saved")
	if c.Platform != PlatformEpic {
		t.Errorf("Platform = %q, want %q", c.Platform, PlatformEpic)
	}
	if NormPath(c.InstallDir) != NormPath(install) {
		t.Errorf("InstallDir = %q, want %q", c.InstallDir, install)
	}
}
