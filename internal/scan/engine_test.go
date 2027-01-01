package scan

import "testing"

func TestKindFromInstallDir(t *testing.T) {
	f := fake(t)
	f.put("unityDll/UnityPlayer.dll")
	f.put("unityCrash/UnityCrashHandler64.exe")
	f.put("unityData/MyGame_Data/globalgamemanagers")
	f.put("unityManaged/MyGame_Data/Managed/Assembly-CSharp.dll")
	f.put("unrealProject/MyGame.uproject")
	f.put("unrealManifest/Manifest_NonUFSFiles_Win64.txt")
	f.put("unrealEngine/Engine/Binaries/Win64/Game.exe")
	f.put("rageRpf/common.rpf")
	f.put("rageGta/GTA5.exe")
	f.put("rageGtaEnhanced/GTA5_Enhanced.exe")
	f.put("rageRdr2/RDR2.exe")
	f.put("ai6winDriver/emotedriver.dll")
	f.put("ai6winInfo/data.arc")
	writeText(t, f.at("ai6winInfo/FileInfo.xml"), `<GameFile><ScriptArchive>script.arc</ScriptArchive></GameFile>`)
	f.put("ai6winBareInfo/FileInfo.xml")
	writeText(t, f.at("nscripter/0.txt"), "*define\nsavenumber 10\ngame\n*start\nend\n")
	writeText(t, f.at("nscripterBad/nscript.dat"), "not a script")
	f.put("rpgmaker/RPG_RT.ini")
	f.put("rpgmaker/Save01.lsd")
	f.put("plain/readme.txt")
	f.mkdir("empty")

	cases := []struct {
		dir  string
		want string
	}{
		{"unityDll", "unity"},
		{"unityCrash", "unity"},
		{"unityData", "unity"},
		{"unityManaged", "unity"},
		{"unrealProject", "unreal"},
		{"unrealManifest", "unreal"},
		{"unrealEngine", "unreal"},
		{"rageRpf", "rage"},
		{"rageGta", "rage"},
		{"rageGtaEnhanced", "rage"},
		{"rageRdr2", "rage"},
		{"ai6winDriver", "ai6win"},
		{"ai6winInfo", "ai6win"},
		{"ai6winBareInfo", ""},
		{"nscripter", "nscripter"},
		{"nscripterBad", ""},
		{"rpgmaker", "rpgmaker"},
		{"plain", ""},
		{"empty", ""},
		{"missing", ""},
	}
	for _, tc := range cases {
		if got := KindFromInstallDir(f.at(tc.dir)); got != tc.want {
			t.Errorf("KindFromInstallDir(%s) = %q, want %q", tc.dir, got, tc.want)
		}
	}
}

func TestRockstarPresetsUseRAGE(t *testing.T) {
	f := fake(t)
	f.put("Documents/Rockstar Games/GTA V/Profiles/ABC/save.dat")
	f.put("Documents/Rockstar Games/Red Dead Redemption 2/Profiles/ABC/save.dat")
	cands := Scan(f.roots())
	for _, key := range []string{
		"Documents/Rockstar Games/GTA V/Profiles",
		"Documents/Rockstar Games/Red Dead Redemption 2/Profiles",
	} {
		c := f.find(cands, key)
		if c.Kind != "rage" || !c.Trusted {
			t.Errorf("%s: Kind = %q trusted = %v, want rage and trusted", key, c.Kind, c.Trusted)
		}
	}
}

func TestScanReadsEngineFromInstallDir(t *testing.T) {
	f := fake(t)
	f.put("LocalLow/Studio/UnityGame/slot1.sav")
	f.put("Steam/steamapps/appmanifest_555.acf")
	manifest := `"AppState"
{
	"appid"		"555"
	"name"		"UnityGame"
	"installdir"	"UnityGame"
}
`
	writeText(t, f.at("Steam/steamapps/appmanifest_555.acf"), manifest)
	f.put("Steam/steamapps/common/UnityGame/UnityPlayer.dll")
	f.put("Steam/steamapps/common/UnityGame/UnityGame_Data/globalgamemanagers")

	c := f.find(Scan(f.roots()), "LocalLow/Studio/UnityGame")
	if c.Kind != "unity" || !c.Trusted {
		t.Errorf("Kind = %q trusted = %v, want unity and trusted from the install dir", c.Kind, c.Trusted)
	}
	if c.Platform != PlatformSteam {
		t.Errorf("Platform = %q, want %q", c.Platform, PlatformSteam)
	}
}
