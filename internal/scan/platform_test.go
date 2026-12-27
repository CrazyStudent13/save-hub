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
		{`C:\XboxGames\Forza`, PlatformXbox},
		{`C:\Program Files (x86)\Battle.net\Overwatch`, PlatformBattleNet},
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
