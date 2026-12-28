package scan

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// 安装目录顶层有游戏 exe、里面 save/save_b 有存档时，按最近写入的存档目录生成候选。
func TestInstallSaveCandidatesPickLatestSaveDir(t *testing.T) {
	f := fake(t)
	install := "Games/SampleGame"
	f.put(install + "/SampleGame.exe")
	f.put(install + "/Unins000.exe")
	old := time.Now().Add(-2 * time.Hour)
	recent := time.Now().Add(-time.Minute)
	for _, name := range []string{"save", "save_b"} {
		for _, file := range []string{"FLAG101", "SaveData101.dat", "sel101"} {
			writeText(t, f.at(install+"/"+name+"/"+file), name+file)
		}
		stamp := old
		if name == "save_b" {
			stamp = recent
		}
		for _, file := range []string{"FLAG101", "SaveData101.dat", "sel101"} {
			if err := os.Chtimes(f.at(install+"/"+name+"/"+file), stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
	}
	guesses := []DirGuess{{Path: f.at(install)}}
	cands := ScanWithGuesses(f.roots(), guesses)
	var found *Candidate
	for i := range cands {
		if cands[i].InstallDir == f.at(install) {
			found = &cands[i]
		}
	}
	if found == nil {
		t.Fatalf("no candidate for the install directory: %+v", cands)
	}
	if found.Name != "SampleGame" || found.Path != f.at(install+"/save_b") {
		t.Errorf("candidate = name %q path %q, want SampleGame and the newest save_b", found.Name, found.Path)
	}
	if found.Kind != "" || !found.Trusted || !slices.Contains(found.ExeNames, "samplegame.exe") {
		t.Errorf("candidate = kind %q trusted %v exeNames %v", found.Kind, found.Trusted, found.ExeNames)
	}
	if !slices.Contains(found.InstallExes, "samplegame.exe") || slices.Contains(found.ExeNames, "unins000.exe") {
		t.Errorf("ExeNames = %v, InstallExes = %v", found.ExeNames, found.InstallExes)
	}
	if want := []string{f.at(install + "/save_b"), f.at(install + "/save")}; !slices.Equal(found.SavePaths(), want) {
		t.Errorf("SavePaths = %v, want newest first then the other save directory", found.SavePaths())
	}
}

// 主程序叫 Game.exe 的游戏不把通用名写进 ExeNames，主程序留在 InstallExes 里，
// 运行时靠安装目录路径认，免得别的游戏跑 Game.exe 时也被当成它在运行。
func TestInstallSaveCandidatesKeepGenericExeOutOfExeNames(t *testing.T) {
	f := fake(t)
	install := "Games/Leanna"
	f.put(install + "/Game.exe")
	for _, name := range []string{"FLAG101", "SaveData101.dat", "sel101"} {
		writeText(t, f.at(install+"/save/"+name), name)
	}
	cands := ScanWithGuesses(f.roots(), []DirGuess{{Path: f.at(install)}})
	if len(cands) != 1 {
		t.Fatalf("candidates = %+v, want 1", cands)
	}
	c := cands[0]
	if slices.Contains(c.ExeNames, "game.exe") {
		t.Errorf("ExeNames = %v, game.exe is generic and must not be listed", c.ExeNames)
	}
	if !slices.Contains(c.InstallExes, "game.exe") {
		t.Errorf("InstallExes = %v, want game.exe kept for the install-dir rule", c.InstallExes)
	}
}

// 没有游戏 exe、或者 save 目录里没有能认出的存档，都不生成候选。
func TestInstallSaveCandidatesNeedGameExeAndSaves(t *testing.T) {
	f := fake(t)
	noExe := "Games/NoExe"
	writeText(t, f.at(noExe+"/save/SaveData101.dat"), "save")
	noSaves := "Games/NoSaves"
	f.put(noSaves + "/NoSaves.exe")
	writeText(t, f.at(noSaves+"/save/readme.txt"), "notes")
	bundled := "Games/Bundled"
	f.put(bundled + "/Bundled.exe")
	writeText(t, f.at(bundled+"/全CG存档/SaveData101.dat"), "save")
	bundled2 := "Games/Bundled2"
	f.put(bundled2 + "/Bundled2.exe")
	writeText(t, f.at(bundled2+"/全回想存档/SaveData101.dat"), "save")
	launcher := "Games/Ubisoft Game Launcher"
	f.put(launcher + "/UbisoftGameLauncher.exe")
	writeText(t, f.at(launcher+"/savegames/SaveData101.dat"), "save")
	patch := "Games/补丁"
	f.put(patch + "/Sample.exe")
	writeText(t, f.at(patch+"/save/SaveData101.dat"), "save")
	guesses := []DirGuess{
		{Path: f.at(noExe)}, {Path: f.at(noSaves)}, {Path: f.at(bundled)}, {Path: f.at(bundled2)},
		{Path: f.at(launcher)}, {Path: f.at(patch)},
	}
	if cands := ScanWithGuesses(f.roots(), guesses); len(cands) != 0 {
		t.Errorf("candidates = %+v, want none", cands)
	}
}

// 已有同名候选的游戏不再按安装目录里的存档另建一条，免得同款游戏出现两次。
func TestInstallSaveCandidatesSkipAlreadyClaimedInstall(t *testing.T) {
	f := fake(t)
	install := "Games/SampleGame"
	f.put(install + "/SampleGame.exe")
	writeText(t, f.at(install+"/save/SaveData101.dat"), "save")
	existing := []Candidate{{
		Name: "Sample Game", Path: f.at("Roaming/LocalLow/Example/Sample Game"), Kind: "unity", Trusted: true,
	}}
	if got := installSaveCandidates(existing, nil, []DirGuess{{Path: f.at(install)}}); len(got) != 0 {
		t.Errorf("duplicate candidates = %+v, want none", got)
	}
}

// Documents 下的游戏目录里，save_base 这类带下划线的变体也要认出来。
func TestDocumentsSaveDirVariant(t *testing.T) {
	f := fake(t)
	saveDir := "Documents/Level Ichi/The Runaway Girl And Me/save_base"
	writeText(t, f.at(saveDir+"/gamesave_001.gd"), "state")
	writeText(t, f.at(saveDir+"/gamesave_001.rst"), "rest")
	writeText(t, f.at(saveDir+"/thumb_001.png"), "image")
	f.check(Scan(f.roots()), map[string]want{
		saveDir: {"The Runaway Girl And Me", "", true},
	})
}

func TestTopLevelExeStems(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Game.exe"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Helper.EXE"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := topLevelExeStems(entries); !slices.Equal(got, []string{"game", "helper"}) {
		t.Errorf("topLevelExeStems = %v, want [game helper]", got)
	}
}
