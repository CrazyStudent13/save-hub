package scan

import (
	"slices"
	"testing"
)

// Ren'Py 游戏的存档同时写在 AppData 和 game\saves。安装目录在任意磁盘上时，
// 按内容相同的存档把安装目录接到已有的 AppData 条目上，不新增重复条目。
func TestRenpyInstallLinksAppDataEntry(t *testing.T) {
	f := fake(t)
	install := "Games/SampleGame"
	writeText(t, f.at(install+"/renpy/bootstrap.py"), "# renpy")
	f.put(install + "/SampleGame.exe")
	writeText(t, f.at(install+"/game/saves/1-1-LT1.save"), "save")
	writeText(t, f.at("Roaming/RenPy/samplegame-steam/persistent"), "persist")
	writeText(t, f.at("Roaming/RenPy/samplegame-steam/1-1-LT1.save"), "save")

	guesses := []DirGuess{{Key: NormName("SampleGame"), Path: f.at(install)}}
	cands := ScanWithGuesses(f.roots(), guesses)
	if len(cands) != 1 {
		t.Fatalf("candidates = %d %+v, want the single linked AppData entry", len(cands), cands)
	}
	c := cands[0]
	if c.Path != f.at("Roaming/RenPy/samplegame-steam") {
		t.Errorf("Path = %q, want the AppData save directory", c.Path)
	}
	if c.Name != "SampleGame" {
		t.Errorf("Name = %q, want the install folder name", c.Name)
	}
	if c.RenameFrom != "samplegame-steam" {
		t.Errorf("RenameFrom = %q, want the old save-directory name", c.RenameFrom)
	}
	if c.InstallDir != f.at(install) || c.Kind != "renpy" || !c.Trusted {
		t.Errorf("linked candidate = %+v, want install directory, renpy kind and trusted", c)
	}
	if !slices.Contains(c.ExeNames, "samplegame.exe") || !slices.Contains(c.InstallExes, "samplegame.exe") {
		t.Errorf("ExeNames = %v, InstallExes = %v, want samplegame.exe", c.ExeNames, c.InstallExes)
	}
	wantPaths := []string{f.at("Roaming/RenPy/samplegame-steam"), f.at(install + "/game/saves")}
	if got := c.SavePaths(); !slices.Equal(got, wantPaths) {
		t.Errorf("SavePaths = %v, want %v", got, wantPaths)
	}
}

// 没有 AppData 存档目录时，game\saves 本身就是可管理的存档目录。
func TestRenpyInstallUsesGameLocalSaves(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("Hgame/[PC]示例游戏/renpy/bootstrap.py"), "# renpy")
	f.put("Hgame/[PC]示例游戏/Sample.exe")
	writeText(t, f.at("Hgame/[PC]示例游戏/game/saves/1-1-LT1.save"), "save")

	guesses := []DirGuess{{Path: f.at("Hgame/[PC]示例游戏")}}
	cands := ScanWithGuesses(f.roots(), guesses)
	if len(cands) != 1 {
		t.Fatalf("candidates = %d %+v, want 1", len(cands), cands)
	}
	c := cands[0]
	if c.Name != "示例游戏" || c.Path != f.at("Hgame/[PC]示例游戏/game/saves") {
		t.Errorf("candidate = %+v, want cleaned folder name and game/saves", c)
	}
	if c.InstallDir != f.at("Hgame/[PC]示例游戏") || c.Kind != "renpy" || !c.Trusted {
		t.Errorf("candidate = %+v, want install directory, renpy kind and trusted", c)
	}
}

// 不同游戏的存档文件名可能一样（都是 1-1-LT1.save），内容不同的不能接在一起。
func TestRenpyInstallDoesNotLinkDifferentSaves(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("Games/Other Game/renpy/bootstrap.py"), "# renpy")
	f.put("Games/Other Game/OtherGame.exe")
	writeText(t, f.at("Games/Other Game/game/saves/1-1-LT1.save"), "other save")
	writeText(t, f.at("Roaming/RenPy/first-game/persistent"), "persist")
	writeText(t, f.at("Roaming/RenPy/first-game/1-1-LT1.save"), "save")

	guesses := []DirGuess{{Path: f.at("Games/Other Game")}}
	cands := ScanWithGuesses(f.roots(), guesses)
	if len(cands) != 2 {
		t.Fatalf("candidates = %d %+v, want the AppData game and the separate install game", len(cands), cands)
	}
	byName := map[string]Candidate{}
	for _, c := range cands {
		byName[c.Name] = c
	}
	if c, ok := byName["first-game"]; !ok || c.InstallDir != "" || c.Path != f.at("Roaming/RenPy/first-game") {
		t.Errorf("AppData candidate = %+v, want unlinked first-game", c)
	}
	if c, ok := byName["Other Game"]; !ok || c.InstallDir != f.at("Games/Other Game") || c.Path != f.at("Games/Other Game/game/saves") {
		t.Errorf("install candidate = %+v, want separate Other Game linked to its own saves", c)
	}
}

// 只有 renpy 和 game 两个目录名、没有运行时文件的，不当作 Ren'Py 安装。
func TestRenpyInstallNeedsRuntimeMarker(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("Games/Fake/renpy/something.txt"), "x")
	f.put("Games/Fake/Fake.exe")
	writeText(t, f.at("Games/Fake/game/saves/1-1-LT1.save"), "save")
	guesses := []DirGuess{{Path: f.at("Games/Fake")}}
	if cands := ScanWithGuesses(f.roots(), guesses); len(cands) != 0 {
		t.Errorf("candidates = %+v, want none for a directory without Ren'Py runtime files", cands)
	}
}
