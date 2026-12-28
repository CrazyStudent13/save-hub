package scan

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeText(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// RPG Maker MV：package.json 的 main=www/index.html，存档在 www/save/fileN.rpgsave。
func TestDetectRPGMakerMV(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("Install/package.json"), `{"name":"KADOKAWA/RPGMV","main":"www/index.html"}`)
	f.put("Install/www/js/rpg_core.js")
	f.put("Install/www/save/file1.rpgsave")
	f.put("Install/www/save/global.rpgsave")
	if got := detectRPGMaker(f.at("Install")); got != f.at("Install/www/save") {
		t.Errorf("detectRPGMaker = %q, want Install/www/save", f.key(got))
	}
}

// 有些 MV 打包在 data\ 下（根目录 exe 只是启动器）：package.json main=www/index.html。
func TestDetectRPGMakerMVNested(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("Install/data/package.json"), `{"main":"www/index.html"}`)
	f.put("Install/data/www/js/rpg_core.js")
	f.put("Install/data/www/save/file1.rpgsave")
	if got := detectRPGMaker(f.at("Install")); got != f.at("Install/data/www/save") {
		t.Errorf("detectRPGMaker = %q, want Install/data/www/save", f.key(got))
	}
}

// RPG Maker MZ：main=index.html，js/rmmz_core.js，存档在 save/。
func TestDetectRPGMakerMZ(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("Install/package.json"), `{"name":"rmmz-game","main":"index.html"}`)
	f.put("Install/js/rmmz_core.js")
	f.put("Install/save/file0.rmmzsave")
	f.put("Install/save/file1.rmmzsave")
	if got := detectRPGMaker(f.at("Install")); got != f.at("Install/save") {
		t.Errorf("detectRPGMaker = %q, want Install/save", f.key(got))
	}
}

// 只有 global/config 不算 RPG Maker 存档目录；Unreal/Unity 的 Game.ini 也不是 RGSS。
func TestDetectRPGMakerRejectsFalsePositives(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("Unreal/Game.ini"), "[/Script/EngineSettings.GameMapsSettings]\nGameDefaultMap=/Game/Maps/Lobby\n")
	f.put("Unreal/Saved/Config/WindowsNoEditor/Game.ini")
	if got := detectRPGMaker(f.at("Unreal")); got != "" {
		t.Errorf("Unreal Game.ini detected as RPG Maker: %q", got)
	}
	f.put("Empty/package.json")
	f.put("Empty/js/rmmz_core.js")
	f.put("Empty/save/config.rmmzsave")
	f.put("Empty/save/global.rmmzsave")
	if got := detectRPGMaker(f.at("Empty")); got != "" {
		t.Errorf("directory with only config/global detected: %q", got)
	}
}

// 老引擎：Game.ini 里有 RGSS + SaveN.rvdata2；RPG_RT + SaveN.lsd。
func TestDetectRPGMakerLegacy(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("RGSS/Game.ini"), "[Game]\nLibrary=RGSS300.dll\nScripts=Data\\Scripts.rvdata2\n")
	f.put("RGSS/Data/Scripts.rvdata2")
	f.put("RGSS/Save01.rvdata2")
	if got := detectRPGMaker(f.at("RGSS")); got != f.at("RGSS") {
		t.Errorf("RGSS detectRPGMaker = %q, want RGSS root", f.key(got))
	}
	writeText(t, f.at("RT/RPG_RT.ini"), "[RPG_RT]\nGameTitle=Test\n")
	f.put("RT/Save01.lsd")
	if got := detectRPGMaker(f.at("RT")); got != f.at("RT") {
		t.Errorf("RPG_RT detectRPGMaker = %q, want RT root", f.key(got))
	}
}

// 候选：Steam 安装目录直接识别；GuessDirs 的非 Steam 目录也识别，备份/下载目录跳过，已存在的存档目录不重复。
func TestRPGMakerCandidates(t *testing.T) {
	f := fake(t)
	mv := func(root string) {
		writeText(t, f.at(root+"/package.json"), `{"main":"www/index.html"}`)
		f.put(root + "/www/js/rpg_core.js")
		f.put(root + "/www/save/file1.rpgsave")
	}
	mv("SteamGame")
	mv("Hgame/MyGame")
	mv("Download/BackupGame")
	apps := map[string]steamApp{"1012030": {Name: "Steam RPG", InstallDir: f.at("SteamGame")}}
	guesses := []DirGuess{
		{Path: f.at("Hgame/MyGame")},
		{Path: f.at("Download/BackupGame")},
	}
	cands := rpgMakerCandidates(nil, apps, guesses)
	if len(cands) != 2 {
		t.Fatalf("candidates = %d %+v, want 2", len(cands), cands)
	}
	byName := map[string]Candidate{}
	for _, c := range cands {
		byName[c.Name] = c
	}
	s, ok := byName["Steam RPG"]
	if !ok || s.SteamAppID != "1012030" || s.Kind != "rpgmaker" || s.Path != f.at("SteamGame/www/save") || !s.Trusted {
		t.Errorf("steam candidate = %+v", s)
	}
	g, ok := byName["MyGame"]
	if !ok || g.InstallDir != f.at("Hgame/MyGame") || g.Path != f.at("Hgame/MyGame/www/save") || g.SteamAppID != "" {
		t.Errorf("guess candidate = %+v", g)
	}
	// 已经存在的同目录候选不重复添加。
	existing := []Candidate{{Name: "Already", Path: f.at("Hgame/MyGame/www/save")}}
	if got := rpgMakerCandidates(existing, nil, []DirGuess{{Path: f.at("Hgame/MyGame")}}); len(got) != 0 {
		t.Errorf("duplicate candidate added: %+v", got)
	}
}

// 候选的进程名取安装目录里真实的 exe，不再按游戏名猜；Game.exe、RPG_RT.exe 这类通用外壳
// 不按名字认，留在 InstallExes 里靠安装目录判断。
func TestRPGMakerCandidatesUseInstallExeNames(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("Games/RT/RPG_RT.ini"), "[RPG_RT]\nGameTitle=Test\n")
	f.put("Games/RT/RPG_RT.exe")
	f.put("Games/RT/Save01.lsd")

	writeText(t, f.at("Games/MV/package.json"), `{"main":"www/index.html"}`)
	f.put("Games/MV/www/js/rpg_core.js")
	f.put("Games/MV/www/save/file1.rpgsave")
	f.put("Games/MV/MyGame.exe")

	writeText(t, f.at("Games/MVGeneric/package.json"), `{"main":"www/index.html"}`)
	f.put("Games/MVGeneric/www/js/rpg_core.js")
	f.put("Games/MVGeneric/www/save/file1.rpgsave")
	f.put("Games/MVGeneric/Game.exe")

	guesses := []DirGuess{
		{Path: f.at("Games/RT")},
		{Path: f.at("Games/MV")},
		{Path: f.at("Games/MVGeneric")},
	}
	cands := ScanWithGuesses(f.roots(), guesses)

	rt := f.find(cands, "Games/RT")
	if len(rt.ExeNames) != 0 || !slices.Contains(rt.InstallExes, "rpg_rt.exe") {
		t.Errorf("RT: ExeNames = %v, InstallExes = %v", rt.ExeNames, rt.InstallExes)
	}
	mv := f.find(cands, "Games/MV/www/save")
	if !slices.Equal(mv.ExeNames, []string{"mygame.exe"}) {
		t.Errorf("MV: ExeNames = %v, want [mygame.exe]", mv.ExeNames)
	}
	generic := f.find(cands, "Games/MVGeneric/www/save")
	if len(generic.ExeNames) != 0 || !slices.Contains(generic.InstallExes, "game.exe") {
		t.Errorf("MVGeneric: ExeNames = %v, InstallExes = %v", generic.ExeNames, generic.InstallExes)
	}
}

// 文档目录里直接放着 SaveN.rvdata2 这类老存档也算信号；只有 global.rmmzsave 不算。
func TestScanSignalsRPGMakerSaveNames(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("Documents/LegacyGame/Save01.rvdata2"), "save")
	writeText(t, f.at("Documents/OnlyGlobal/global.rmmzsave"), "global")
	f.check(Scan(f.roots()), map[string]want{
		"Documents/LegacyGame": {"LegacyGame", "", true},
	})
}
