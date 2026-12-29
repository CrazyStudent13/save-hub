package saves

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func at(name string, sec int64) File {
	return File{Name: name, Size: 10, Modified: time.Unix(1700000000+sec, 0)}
}

// AI6WIN：同一个编号的 FLAG / SaveData / sel / thm 是一格存档；001..100 手动，101..110 快速，111..120 自动。
// 全局 000、onemes、空位（含残留的大 sel）、删档残留和超出 120 的旧文件都放回其他文件。
func TestAI6WinSlotsGroupedByNumber(t *testing.T) {
	f := func(name string, size int64, sec int64) File {
		return File{Name: name, Size: size, Modified: time.Unix(1700000000+sec, 0)}
	}
	l := Analyze([]File{
		f("FLAG000", 16848, 0), f("SaveData000.dat", 4, 0), f("onemes.dat", 7500, 0),
		f("FLAG010", 16863, 1), f("SaveData010.dat", 227, 1), f("sel010", 599892, 1), f("thm010", 82944, 1),
		f("FLAG101", 16863, 2), f("SaveData101.dat", 227, 2), f("sel101", 599892, 2), f("thm101", 82944, 2),
		f("FLAG102", 16848, 3), f("SaveData102.dat", 4, 3), f("sel102", 8, 3), f("thm102", 256, 3),
		f("FLAG105", 16848, 4), f("SaveData105.dat", 4, 4), f("sel105", 47673, 4), f("thm105", 256, 4),
		f("FLAG109", 16848, 5), f("SaveData109.dat", 128, 5),
		f("FLAG111", 16848, 6), f("SaveData111.dat", 128, 6),
		f("FLAG112", 16848, 7), f("SaveData112.dat", 4, 7), f("sel112", 47673, 7), f("thm112", 82944, 7),
		f("FLAG120", 16848, 8), f("SaveData120.dat", 142, 8),
		f("FLAG150", 16848, 9), f("SaveData150.dat", 128, 9),
		f("FLAG165", 16848, 10), f("SaveData165.dat", 65, 10),
		f("FLAG315", 16848, 11), f("SaveData315.dat", 65, 11),
	})
	if got, want := labels(l), []string{"存档 10", "快速存档 01", "快速存档 09", "自动存档 01", "自动存档 10"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	wantAuto := map[string]bool{
		"存档 10":   false,
		"快速存档 01": true,
		"快速存档 09": true,
		"自动存档 01": true,
		"自动存档 10": true,
	}
	for _, s := range l.Slots {
		if s.Auto != wantAuto[s.Label] {
			t.Errorf("slot %q auto = %v, want %v", s.Label, s.Auto, wantAuto[s.Label])
		}
		if s.Label == "快速存档 01" {
			want := []string{"FLAG101", "SaveData101.dat", "sel101", "thm101"}
			if !equal(s.Files, want) {
				t.Errorf("slot 101 files = %v, want %v", s.Files, want)
			}
		}
	}
	other := map[string]bool{}
	for _, f := range l.Other {
		other[f.Name] = true
	}
	for _, name := range []string{
		"FLAG000", "SaveData000.dat", "onemes.dat",
		"FLAG102", "SaveData102.dat", "sel102", "thm102",
		"FLAG105", "SaveData105.dat", "sel105", "thm105",
		"FLAG112", "SaveData112.dat", "sel112", "thm112",
		"FLAG150", "SaveData150.dat", "FLAG165", "SaveData165.dat", "FLAG315", "SaveData315.dat",
	} {
		if !other[name] {
			t.Errorf("%s should be in other files", name)
		}
	}
	for _, name := range []string{"FLAG010", "sel010", "thm010", "FLAG101", "sel101", "FLAG109", "FLAG111", "FLAG120"} {
		if other[name] {
			t.Errorf("%s should be in a save slot", name)
		}
	}
}

// AI6WIN 的手动存档编号连续时，不能被按时间轮转的自动存档判定改成自动存档。
func TestAI6WinManualSlotsNotRetaggedAsAutoRing(t *testing.T) {
	f := func(n int, sec int64) []File {
		num := fmt.Sprintf("%03d", n)
		return []File{
			{Name: "FLAG" + num, Size: 16848, Modified: time.Unix(1700000000+sec, 0)},
			{Name: "SaveData" + num + ".dat", Size: 128, Modified: time.Unix(1700000000+sec, 0)},
		}
	}
	var files []File
	files = append(files, f(10, 5)...)
	for i, n := range []int{11, 12, 13, 14} {
		files = append(files, f(n, int64(i))...)
	}
	l := Analyze(files)
	for _, s := range l.Slots {
		if s.Auto {
			t.Fatalf("manual slot %q should not be auto", s.Label)
		}
	}
	if got, want := labels(l), []string{"存档 10", "存档 11", "存档 12", "存档 13", "存档 14"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
}

func labels(l Layout) []string {
	out := make([]string, 0, len(l.Slots))
	for _, s := range l.Slots {
		out = append(out, s.Label)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// 逸剑风云决那种：一个编号一个 .sav，Config/Logs 不是存档，JHSaveConfig.sav 是配置。
func TestNumberedSavesSkipConfigAndLogs(t *testing.T) {
	l := Analyze([]File{
		at("76561198000000000/SaveGames/0.sav", 0),
		at("76561198000000000/SaveGames/1.sav", 1),
		at("76561198000000000/SaveGames/10.sav", 2),
		at("76561198000000000/SaveGames/JHSaveConfig.sav", 3),
		at("76561198000000000/SaveGames/steam_autocloud.vdf", 4),
		at("Config/WindowsNoEditor/Engine.ini", 5),
		at("Logs/Wandering_Sword.log", 6),
	})
	if got, want := labels(l), []string{"存档 0", "存档 1", "存档 10"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if len(l.Other) != 4 {
		t.Errorf("other = %d, want 4", len(l.Other))
	}
}

// 觅长生那种：一个存档位是 16 个不同名字、同一编号的文件；顺带过滤 Unity 分析数据和日志。
func TestMultiFileSlotGroupedByNumber(t *testing.T) {
	var files []File
	for _, slot := range []string{"0", "1"} {
		files = append(files,
			at("Avatar"+slot+"_0.sav", 0),
			at("AvatarInfo"+slot+"_0.sav", 0),
			at("AvatarBackpackJsonData"+slot+"_0.sav", 0),
			at("StreamData"+slot+"_0.sav", 0),
		)
	}
	files = append(files,
		at("TuJianSave.sav", 5),
		at("output_log.txt", 6),
		at("steam_autocloud.vdf", 7),
		at("觅长生-0.9.1.html", 8),
		at("Unity/local.491fe801/Analytics/config", 9),
	)
	l := Analyze(files)
	if got, want := labels(l), []string{"存档 0", "存档 1", "TuJianSave"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	s := l.Slots[0]
	if len(s.Files) != 4 || s.Primary != "AvatarInfo0_0.sav" {
		t.Errorf("slot0 = %+v, want 4 files with AvatarInfo primary", s)
	}
	if len(l.Other) != 4 {
		t.Errorf("other = %v, want 4 files", l.Other)
	}
}

// Yakuzarogue 那种：PlayerSave\PlayerSaveN.bin 每格一个，GlobalSave.bin 是全局数据不占存档位。
func TestPlayerSaveNumberedSlots(t *testing.T) {
	files := []File{at("GlobalSave.bin", 0)}
	for i := 1; i <= 7; i++ {
		files = append(files, at(fmt.Sprintf("PlayerSave/PlayerSave%d.bin", i), int64(i)))
	}
	l := Analyze(files)
	if got, want := labels(l), []string{"存档 1", "存档 2", "存档 3", "存档 4", "存档 5", "存档 6", "存档 7"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if l.Slots[0].Primary != "PlayerSave/PlayerSave1.bin" || l.Slots[0].Auto {
		t.Errorf("slot 1 = %+v", l.Slots[0])
	}
	if len(l.Other) != 1 || l.Other[0].Name != "GlobalSave.bin" {
		t.Errorf("other = %v, want GlobalSave.bin", l.Other)
	}
}

// 以 save 收尾再直接跟编号的文件按编号分格；编号前的词带 auto 的算自动存档。
func TestSaveSuffixNumberedSlots(t *testing.T) {
	l := Analyze([]File{
		at("Save01.sav", 0),
		at("GameSave2.bin", 1),
		at("AutoSave3.bin", 2),
	})
	if got, want := labels(l), []string{"存档 1", "存档 2", "自动存档 3"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if !l.Slots[2].Auto {
		t.Errorf("AutoSave3 should be auto: %+v", l.Slots[2])
	}
}

// Ntraholic 那种：名字末尾是存档编号、扩展名是自己定的。
func TestTrailingNumberAndUnknownExtension(t *testing.T) {
	var files []File
	for i, n := range []string{"20", "21", "27"} {
		files = append(files, at("ntraholic2_1_"+n+".dontdeletethisdata", int64(i)))
	}
	l := Analyze(files)
	if got, want := labels(l), []string{"存档 20", "存档 21", "存档 27"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if l.Slots[2].Key == "" || l.Slots[2].Primary != "ntraholic2_1_27.dontdeletethisdata" {
		t.Errorf("slot = %+v", l.Slots[2])
	}
}

// Ren'Py 的自动/手动存档各算一个，sync 目录里的副本是重复的，persistent 是全局数据，都不算存档位。
func TestRenpyAutoAndManual(t *testing.T) {
	l := Analyze([]File{
		at("auto-1-LT1.save", 0),
		at("auto-2-LT1.save", 100),
		at("1-1-LT1.save", 50),
		at("persistent", 60),
		at("sync/auto-1-LT1.save", 0),
		at("sync/1-1-LT1.save", 50),
	})
	if got, want := labels(l), []string{"存档 1", "自动存档 1", "自动存档 2"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if len(l.Other) != 3 {
		t.Errorf("persistent and sync copies should be other, got %v", l.Other)
	}
}

// 同一秒写的 savedata.ini 和 inventory.sav 是同一个手动存档；
// autosave.ini 和 inventory_auto.sav 虽然差 18 秒，但没编号，按同目录的自动存档并成一格；config.ini 是配置。
func TestSameSecondPairingAndConfigSkip(t *testing.T) {
	l := Analyze([]File{
		at("savedata.ini", 10),
		at("inventory.sav", 10),
		at("autosave.ini", 5),
		at("inventory_auto.sav", 23),
		at("config.ini", 10),
	})
	if got, want := labels(l), []string{"savedata", "自动存档"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if l.Slots[0].Auto || len(l.Slots[0].Files) != 2 {
		t.Errorf("savedata slot = %+v, want both savedata.ini and inventory.sav", l.Slots[0])
	}
	if !l.Slots[1].Auto || len(l.Slots[1].Files) != 2 {
		t.Errorf("autosave slot = %+v, want one auto slot with autosave.ini and inventory_auto.sav", l.Slots[1])
	}
	if len(l.Other) != 1 || l.Other[0].Name != "config.ini" {
		t.Errorf("other = %v, want config.ini", l.Other)
	}
}

// Dark Land 那种：主存档 [SAVE]<uuid>/[SAVE]AUTO 与 External Save Data_N 同一秒修改，要合成一格；
// 没有主存档的孤儿附属文件放回其他文件；只存音量的 SaveFile.es3 标记为 ConfigOnly 后不是存档位。
func TestSidecarPairingAndOrphanSidecars(t *testing.T) {
	l := Analyze([]File{
		at("[SAVE]aaaa1111-0000-0000-0000-000000000000", 100),
		at("External Save Data_2", 100),
		at("[SAVE]bbbb2222-0000-0000-0000-000000000000", 200),
		at("External Save Data_7", 200),
		at("[SAVE]AUTO", 300),
		at("External Save Data_8", 300),
		at("External Save Data_1", 50),
		at("External Save Data_3", 60),
		{Name: "SaveFile.es3", Size: 153, Modified: time.Unix(1700000400, 0), ConfigOnly: true},
	})
	if got, want := labels(l), []string{"存档 aaaa1111", "存档 bbbb2222", "自动存档"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	for _, s := range l.Slots[:2] {
		if len(s.Files) != 2 {
			t.Errorf("slot %q files = %v, want main + sidecar", s.Label, s.Files)
		}
	}
	if s := l.Slots[2]; !s.Auto || len(s.Files) != 2 {
		t.Errorf("auto slot = %+v, want [SAVE]AUTO + External Save Data_8", s)
	}
	if len(l.Other) != 3 {
		t.Errorf("other = %v, want two orphan sidecars and SaveFile.es3", l.Other)
	}
}

// 只有设置字段的 .es3 JSON 不算存档；带进度字段的仍算。
func TestConfigOnlyES3(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "SaveFile.es3")
	if err := os.WriteFile(settings, []byte(`{"LastSoundVolume":{"__type":"float","value":0.4},"SoundVolume":{"__type":"float","value":0.4}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !IsConfigOnly(settings) {
		t.Error("volume-only .es3 should be config only")
	}
	progress := filepath.Join(dir, "save.es3")
	if err := os.WriteFile(progress, []byte(`{"LastSoundVolume":{"value":0.4},"gold":{"value":999}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if IsConfigOnly(progress) {
		t.Error("es3 with progress fields should not be config only")
	}
	sav := filepath.Join(dir, "save.sav")
	if err := os.WriteFile(sav, []byte(`{"SoundVolume":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if IsConfigOnly(sav) {
		t.Error("non-.es3 files are not probed")
	}
}

// Easy Save 3 的 storage_index.es3 是存储索引，不是可读档的存档位；user_data0~3 各是一格。
func TestStorageIndexES3IsNotASlot(t *testing.T) {
	l := Analyze([]File{
		at("storage_index.es3", 0),
		at("user_data0.es3", 1),
		at("user_data1.es3", 2),
		at("user_data2.es3", 3),
		at("user_data3.es3", 4),
	})
	if got, want := labels(l), []string{"user_data0", "user_data1", "user_data2", "user_data3"}; !equal(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
	for _, f := range l.Other {
		if f.Name == "storage_index.es3" {
			return
		}
	}
	t.Errorf("storage_index.es3 should be in other files, got %v", l.Other)
}

// Rockstar 的 Profiles\<SteamID>\Player 是档案配置，不是剧情存档；同目录有 cloudsavedata.dat 时才跳过。
func TestRockstarProfilePlayerIsNotASave(t *testing.T) {
	l := Analyze([]File{
		at("15C47273/cloudsavedata.dat", 0),
		at("15C47273/Player", 0),
		at("15C47273/ProfileSettings", 0),
		at("15C47273/cfg.dat", 0),
		at("15C47273/PRDR31005243678", 0),
		at("15C47273/SRDR30001", 0),
	})
	if got, want := labels(l), []string{"SRDR30001"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if len(l.Other) != 5 {
		t.Errorf("other = %v, want five non-save files", l.Other)
	}
	// 同名文件在没有 cloudsavedata.dat 的目录里不能误伤。
	l = Analyze([]File{at("save/Player", 0)})
	if len(l.Slots) != 1 {
		t.Errorf("standalone Player should still be a candidate: %+v", l.Slots)
	}
}

// RPG Maker MV：fileN 是一格手动档，global/config/common 不是档位；同秒修改不能被并进 fileN。
func TestRPGMakerMVSlots(t *testing.T) {
	l := Analyze([]File{
		at("file1.rpgsave", 10),
		at("file2.rpgsave", 10),
		at("file10.rpgsave", 10),
		at("global.rpgsave", 10),
		at("config.rpgsave", 10),
		at("common.rpgsave", 10),
		at("steam_autocloud.vdf", 20),
	})
	if got, want := labels(l), []string{"存档 1", "存档 2", "存档 10"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if len(l.Other) != 4 {
		t.Errorf("other = %v, want global/config/common rpgsave + steam_autocloud.vdf", l.Other)
	}
	for _, s := range l.Slots {
		if s.Auto {
			t.Errorf("MV slot %q should not be auto", s.Label)
		}
		for _, f := range s.Files {
			if strings.Contains(f, "global") || strings.Contains(f, "config") || strings.Contains(f, "common") {
				t.Errorf("slot %q contains non-slot file %q", s.Label, f)
			}
		}
	}
}

// RPG Maker MZ：file0.rmmzsave 是自动存档，fileN 手动；global/config 不是档位。
func TestRPGMakerMZSlots(t *testing.T) {
	l := Analyze([]File{
		at("file0.rmmzsave", 20),
		at("file1.rmmzsave", 20),
		at("file5.rmmzsave", 20),
		at("global.rmmzsave", 20),
		at("config.rmmzsave", 20),
		at("steam_autocloud.vdf", 20),
	})
	if got, want := labels(l), []string{"存档 1", "存档 5", "自动存档 0"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if !l.Slots[2].Auto {
		t.Errorf("file0.rmmzsave should be auto: %+v", l.Slots[2])
	}
	if len(l.Other) != 3 {
		t.Errorf("other = %v, want global/config rmmzsave + steam_autocloud.vdf", l.Other)
	}
}

// 老 RPG Maker 的 SaveN.* 每格一个；Data/*.rvdata2、Game.rgss3a 是游戏数据不是存档；
// fileN 连续编号且修改时间回卷也不能被当自动存档环。
func TestRPGMakerLegacyAndRingExemption(t *testing.T) {
	l := Analyze([]File{
		at("Save01.rvdata2", 10),
		at("Save02.rvdata2", 10),
		at("Save3.rxdata", 10),
		at("Save04.lsd", 10),
		at("Data/Actors.rvdata2", 10),
		at("Data/Map001.rvdata2", 10),
		at("Data/Scripts.rvdata2", 10),
		at("Game.rgss3a", 10),
		at("Game.ini", 10),
		at("Save/Save05.rvdata2", 10),
	})
	if got, want := labels(l), []string{"存档 1", "存档 2", "存档 3", "存档 4", "存档 5"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if len(l.Other) != 5 {
		t.Errorf("other = %v, want Data/*.rvdata2, Game.rgss3a, Game.ini (5)", l.Other)
	}

	var files []File
	base := time.Unix(1700000000, 0)
	// 12 个手动档，修改时间从旧到新是 2..12、1（发生过回卷）。
	for seq, n := range []int{2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 1} {
		files = append(files, File{
			Name: fmt.Sprintf("file%d.rpgsave", n), Size: 100,
			Modified: base.Add(time.Duration(seq) * time.Hour),
		})
	}
	l = Analyze(files)
	if len(l.Slots) != 12 {
		t.Fatalf("slots = %d, want 12", len(l.Slots))
	}
	for _, s := range l.Slots {
		if s.Auto {
			t.Errorf("RPG Maker manual slot %q was marked auto", s.Label)
		}
	}
}

// WOLF RPG Editor：SaveDataNN.sav 一格一个，同秒写入不能合并；SaveData999 是自动存档，System.sav 不是存档位。
func TestWolfRPGSaveDataSlots(t *testing.T) {
	l := Analyze([]File{
		at("SaveData01.sav", 10),
		at("SaveData02.sav", 10),
		at("SaveData03.sav", 10),
		at("SaveData08.sav", 20),
		at("SaveData999.sav", 20),
		at("System.sav", 20),
		at("steam_autocloud.vdf", 20),
	})
	if got, want := labels(l), []string{"存档 1", "存档 2", "存档 3", "存档 8", "自动存档"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	for i, s := range l.Slots {
		if len(s.Files) != 1 {
			t.Errorf("slot %q files = %v, want single file", s.Label, s.Files)
		}
		wantAuto := i == 4
		if s.Auto != wantAuto {
			t.Errorf("slot %q Auto = %v, want %v", s.Label, s.Auto, wantAuto)
		}
	}
	if len(l.Other) != 2 {
		t.Errorf("other = %v, want System.sav and steam_autocloud.vdf", l.Other)
	}
}

// 同名的不同扩展名合并成同一个存档位；不认识的普通数据文件不算存档。
func TestSameStemAndUnknownData(t *testing.T) {
	l := Analyze([]File{
		at("hero.sav", 0),
		at("hero.dat", 0),
		at("settings.json", 0),
		at("ClientData/User/Default.json", 0),
	})
	if len(l.Slots) != 1 || len(l.Slots[0].Files) != 2 {
		t.Fatalf("slots = %+v, want one slot of two files", l.Slots)
	}
	if len(l.Other) != 2 {
		t.Errorf("other = %v, want settings.json and ClientData/User/Default.json", l.Other)
	}
}

// TheCensorer 那种：Records/1/Record.dat + RecordTitle.dat 是一个存档，ScreenShot.png 是截图，
// UserSettings/UserSetting.dat 是设置。
func TestNumberedSlotDirectories(t *testing.T) {
	l := Analyze([]File{
		at("Records/1/Record.dat", 0),
		at("Records/1/RecordTitle.dat", 0),
		at("Records/1/ScreenShot.png", 0),
		at("Records/2/Record.dat", 10),
		at("Records/2/RecordTitle.dat", 10),
		at("Records/2/ScreenShot.png", 10),
		at("Records/UserSettings/UserSetting.dat", 20),
		File{Name: "Records/5/RecordTitle.dat", Size: 0, Modified: time.Unix(1700000000, 30)},
		at("Player.log", 21),
	})
	if got, want := labels(l), []string{"存档 1", "存档 2"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	for _, s := range l.Slots[:2] {
		if len(s.Files) != 2 || s.Primary != "Record.dat" && s.Primary != "Records/1/Record.dat" && s.Primary != "Records/2/Record.dat" {
			t.Errorf("slot = %+v, want Record.dat and RecordTitle.dat", s)
		}
	}
	// 截图、设置和日志都不是存档位。
	if len(l.Other) != 4 {
		t.Errorf("other = %v, want 4 files (empty placeholder ignored)", l.Other)
	}
}

// 逸剑风云决那种：0..29 是手动存档位，30..59 是环形自动存档（写入顺序 50..59 再回卷到 30..49）。
func TestNumberedSaveRingBecomesAuto(t *testing.T) {
	var files []File
	base := time.Unix(1700000000, 0)
	// 手动存档位：0、1、3..9（3..9 是连续的，但修改时间没有回卷，不能误判）。
	manual := []int{0, 1, 3, 4, 5, 6, 7, 8, 9, 12, 15, 27, 28, 29}
	order := []int{0, 1, 3, 5, 4, 6, 29, 9, 28, 27, 12, 7, 8, 15}
	for seq, n := range order {
		files = append(files, File{Name: fmt.Sprintf("Game/%d.sav", n), Size: 100, Modified: base.Add(time.Duration(seq) * time.Hour)})
	}
	// 自动存档环：mtime 从旧到新是 50..59、30..49。
	ringOrder := []int{50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49}
	for seq, n := range ringOrder {
		files = append(files, File{Name: fmt.Sprintf("Game/%d.sav", n), Size: 100, Modified: base.Add(100*time.Hour + time.Duration(seq)*time.Minute)})
	}
	l := Analyze(files)
	if len(l.Slots) != len(manual)+len(ringOrder) {
		t.Fatalf("slots = %d, want %d", len(l.Slots), len(manual)+len(ringOrder))
	}
	byName := map[string]Slot{}
	for _, s := range l.Slots {
		byName[s.Label] = s
	}
	for _, n := range manual {
		s, ok := byName[fmt.Sprintf("存档 %d", n)]
		if !ok || s.Auto {
			t.Errorf("manual slot %d: ok=%v slot=%+v", n, ok, s)
		}
	}
	for _, n := range ringOrder {
		s, ok := byName[fmt.Sprintf("自动存档 %d", n)]
		if !ok || !s.Auto {
			t.Errorf("ring slot %d: ok=%v slot=%+v", n, ok, s)
		}
	}
}

// 单纯连续（没写满一圈）的编号不能当自动存档。
func TestConsecutiveWithoutWrapIsNotAuto(t *testing.T) {
	var files []File
	base := time.Unix(1700000000, 0)
	for i := 0; i < 8; i++ {
		files = append(files, File{Name: fmt.Sprintf("%d.sav", i), Size: 10, Modified: base.Add(time.Duration(i) * time.Minute)})
	}
	l := Analyze(files)
	for _, s := range l.Slots {
		if s.Auto {
			t.Errorf("slot %q marked auto without wrap", s.Label)
		}
	}
}

// Bakin 那种成对存档：低编号是手动档，高编号另起一段且写入时间连续倒序的是自动存档；
// permanent_*.dat 和 userconf.dat 是全局数据，不放存档位。
func TestPairedNumberedIsolatedAutoBlock(t *testing.T) {
	base := time.Unix(1700000000, 0)
	var files []File
	addPair := func(n int, sec int64) {
		for _, ext := range []string{".gd", ".rst"} {
			files = append(files, File{
				Name:     fmt.Sprintf("gamesave_%03d%s", n, ext),
				Size:     100,
				Modified: base.Add(time.Duration(sec) * time.Second),
			})
		}
	}
	for i, n := range []int{2, 3, 4, 5, 6} {
		sec := int64(100 + i*500)
		addPair(n, sec)
		files = append(files, File{
			Name:     fmt.Sprintf("thumb_%03d.png", n),
			Size:     30,
			Modified: base.Add(time.Duration(sec) * time.Second),
		})
	}
	// 自动存档 81..85，按 85,84,83,82,81 的顺序写入，还没回卷。
	for seq, n := range []int{85, 84, 83, 82, 81} {
		addPair(n, int64(10000+seq*3600))
	}
	files = append(files,
		File{Name: "permanent_eve.dat", Size: 10, Modified: base},
		File{Name: "permanent_mes.dat", Size: 10, Modified: base},
		File{Name: "userconf.dat", Size: 10, Modified: base},
	)
	l := Analyze(files)
	want := []string{
		"存档 002", "存档 003", "存档 004", "存档 005", "存档 006",
		"自动存档 81", "自动存档 82", "自动存档 83", "自动存档 84", "自动存档 85",
	}
	if got := labels(l); !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	for _, s := range l.Slots {
		if len(s.Files) != 2 {
			t.Errorf("slot %q files = %v, want paired .gd/.rst", s.Label, s.Files)
		}
		if strings.HasPrefix(s.Label, "自动存档") != s.Auto {
			t.Errorf("slot %q auto = %v", s.Label, s.Auto)
		}
	}
	slotFiles := map[string]bool{}
	for _, s := range l.Slots {
		for _, name := range s.Files {
			slotFiles[name] = true
		}
	}
	for _, name := range []string{"permanent_eve.dat", "permanent_mes.dat", "userconf.dat", "thumb_002.png"} {
		if slotFiles[name] {
			t.Errorf("%s should not be in a save slot", name)
		}
	}
	if len(l.Other) != 8 {
		t.Errorf("other = %d (%v), want 5 thumbnails + 3 global files", len(l.Other), l.Other)
	}
}

// 葬花那种 Utage 布局：saveAuto 是自动存档，system 和语言目录里的 SaveMessage.es3 是全局/本地化数据。
func TestUtageAutoSaveAndLocalizationNoise(t *testing.T) {
	l := Analyze([]File{
		at("zh/SaveMessage.es3", 0),
		at("Utage/Savezanghua/saveAuto", 10),
		at("Utage/Savezanghua/system", 10),
	})
	if got, want := labels(l), []string{"自动存档"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if !l.Slots[0].Auto {
		t.Errorf("saveAuto slot should be auto: %+v", l.Slots[0])
	}
	if len(l.Other) != 2 {
		t.Errorf("other = %v, want SaveMessage.es3 and Utage system", l.Other)
	}
}

// 初始化备份、系统文件和 NVL Maker 全局数据都不占存档位，真实存档要保留。
func TestEngineBackupAndSystemNoise(t *testing.T) {
	l := Analyze([]File{
		at("savefile.sav", 0),
		at("savefile.sav.initbak1", 0),
		at("system.sav", 0),
		at("system.sav.initbak1", 0),
		at("SystemFile.ds", 0),
		at("SaveData/global.nvlsav", 0),
		at("SaveData/slot1.nvlsav", 10),
	})
	if got, want := labels(l), []string{"savefile", "slot1"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if len(l.Other) != 5 {
		t.Errorf("other = %v, want initbak/system/global files (5)", l.Other)
	}
}

// SteamID 这类长纯数字目录不是存档位文件夹；短数字目录仍按存档文件夹处理。
func TestSteamIDDirectoryIsNotASlotDir(t *testing.T) {
	l := Analyze([]File{
		at("76561198000000000/S0000.sl2", 0),
		at("76561198000000000/savedata001.dat", 10),
		at("76561198000000000/sysdata000.dat", 10),
	})
	if got, want := labels(l), []string{"S0000", "savedata001"}; !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	if len(l.Other) != 1 {
		t.Errorf("other = %v, want sysdata000.dat", l.Other)
	}

	l = Analyze([]File{at("1/Record.dat", 0), at("1/RecordTitle.dat", 0)})
	if got, want := labels(l), []string{"存档 1"}; !equal(got, want) {
		t.Fatalf("short numeric dir slots = %v, want %v", got, want)
	}
}

// 自动存档写满一圈后即使紧挨着手动编号，也能按回卷识别；倒序编号写入同样适用。
func TestShortWrappedDescendingRingBecomesAuto(t *testing.T) {
	base := time.Unix(1700000000, 0)
	var files []File
	for seq, n := range []int{78, 79, 80} {
		files = append(files, File{
			Name:     fmt.Sprintf("gamesave_%03d.gd", n),
			Size:     100,
			Modified: base.Add(time.Duration(seq) * time.Hour),
		})
	}
	// 自动环 81..85 回卷后的修改时间顺序：84,83,82,81,85。
	for seq, n := range []int{84, 83, 82, 81, 85} {
		files = append(files, File{
			Name:     fmt.Sprintf("gamesave_%03d.gd", n),
			Size:     100,
			Modified: base.Add(100*time.Hour + time.Duration(seq)*time.Minute),
		})
	}
	l := Analyze(files)
	want := []string{
		"存档 078", "存档 079", "存档 080",
		"自动存档 81", "自动存档 82", "自动存档 83", "自动存档 84", "自动存档 85",
	}
	if got := labels(l); !equal(got, want) {
		t.Fatalf("slots = %v, want %v", got, want)
	}
	for _, s := range l.Slots {
		if strings.HasPrefix(s.Label, "自动存档") != s.Auto {
			t.Errorf("slot %q auto = %v", s.Label, s.Auto)
		}
	}
}

// 多目录里出现同名存档文件时，第二轮撞名要带上所在目录名，且不能留下尾斜杠。
func TestDedupeLabelsAddsDirectoryForSameFilename(t *testing.T) {
	slots := []Slot{
		{Key: "a", Label: "存档 1", Primary: "save/slot1.dat"},
		{Key: "b", Label: "存档 1", Primary: "save_b/slot1.dat"},
		{Key: "c", Label: "存档 2", Primary: "other/slot2.dat"},
	}
	dedupeLabels(slots)
	want := []string{"slot1（save）", "slot1（save_b）", "存档 2"}
	if got := labels(Layout{Slots: slots}); !equal(got, want) {
		t.Fatalf("labels = %v, want %v", got, want)
	}

	slots = []Slot{
		{Key: "root", Label: "存档 1", Primary: "slot1.dat"},
		{Key: "sub", Label: "存档 1", Primary: "save_b/slot1.dat"},
	}
	dedupeLabels(slots)
	want = []string{"slot1", "slot1（save_b）"}
	if got := labels(Layout{Slots: slots}); !equal(got, want) {
		t.Fatalf("root/sub labels = %v, want %v", got, want)
	}
}
