package scan

import "testing"

func TestSaveSlotLimitAI6Win(t *testing.T) {
	f := fake(t)
	f.put("Driver/emotedriver.dll")
	if got := SaveSlotLimit(KindAI6Win, f.at("Driver")); got != 100 {
		t.Errorf("AI6WIN driver = %d, want 100", got)
	}
	// 老存档库里的条目可能还没记 Kind，按安装目录补认。
	if got := SaveSlotLimit("", f.at("Driver")); got != 100 {
		t.Errorf("empty kind AI6WIN = %d, want 100", got)
	}
	if got := SaveSlotLimit("unity", f.at("Driver")); got != 0 {
		t.Errorf("non AI6WIN kind = %d, want 0", got)
	}

	f.put("Info/data.arc")
	writeText(t, f.at("Info/FileInfo.xml"), `<GameFile><GameExe>game.exe</GameExe></GameFile>`)
	if got := SaveSlotLimit(KindAI6Win, f.at("Info")); got != 100 {
		t.Errorf("AI6WIN FileInfo = %d, want 100", got)
	}

	f.put("NotAI/data.arc")
	f.put("NotAI/FileInfo.xml")
	if got := SaveSlotLimit(KindAI6Win, f.at("NotAI")); got != 0 {
		t.Errorf("unrelated FileInfo = %d, want 0", got)
	}
}

func TestSaveSlotLimitRPGMaker2000(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("RPG2000/RPG_RT.ini"), "[RPG_RT]\nTitle=Test")
	if got := SaveSlotLimit(KindRPGMaker, f.at("RPG2000")); got != 15 {
		t.Errorf("RPG Maker 2000 = %d, want 15", got)
	}
	f.put("RPG2003/RPG_RT.exe")
	if got := SaveSlotLimit(KindRPGMaker, f.at("RPG2003")); got != 15 {
		t.Errorf("RPG Maker 2003 = %d, want 15", got)
	}
	f.mkdir("Plain")
	if got := SaveSlotLimit(KindRPGMaker, f.at("Plain")); got != 0 {
		t.Errorf("plain dir = %d, want 0", got)
	}
}
