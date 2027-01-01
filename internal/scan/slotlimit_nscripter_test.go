package scan

import "testing"

func encodeNScripterXOR(text string) []byte {
	data := []byte(text)
	out := make([]byte, len(data))
	for i, b := range data {
		out[i] = b ^ 0x84
	}
	return out
}

func encodeNScripterSecXOR(text string) []byte {
	key := [...]byte{0x79, 0x57, 0x0d, 0x80, 0x04}
	data := []byte(text)
	out := make([]byte, len(data))
	for i, b := range data {
		out[i] = b ^ key[i%len(key)]
	}
	return out
}

func TestSaveSlotLimitNScripter(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("Plain/0.txt"), "; comment\n*define\nsavenumber 14\ngame\n*start\nsavegame 0\nend\n")
	if got := SaveSlotLimit(KindNScripter, f.at("Plain")); got != 14 {
		t.Errorf("plain 0.txt = %d, want 14", got)
	}
	if got := SaveSlotLimit("", f.at("Plain")); got != 14 {
		t.Errorf("empty kind NScripter = %d, want 14", got)
	}
	if got := SaveSlotLimit("unity", f.at("Plain")); got != 0 {
		t.Errorf("non NScripter kind = %d, want 0", got)
	}
	if got := KindFromInstallDir(f.at("Plain")); got != KindNScripter {
		t.Errorf("KindFromInstallDir = %q, want %q", got, KindNScripter)
	}

	writeText(t, f.at("Dat/nscript.dat"), string(encodeNScripterXOR(
		"*define\nrmenu \"存档\",save,\"读档\",load\ngame\n*start\nend\n")))
	if got := SaveSlotLimit(KindNScripter, f.at("Dat")); got != 9 {
		t.Errorf("nscript.dat default = %d, want 9", got)
	}
	if got := KindFromInstallDir(f.at("Dat")); got != KindNScripter {
		t.Errorf("KindFromInstallDir nscript.dat = %q, want %q", got, KindNScripter)
	}

	writeText(t, f.at("Pscript/pscript.dat"), string(encodeNScripterXOR(
		"*define\nsavenumber 12\ngame\n*start\nsavegame 0\nend\n")))
	if got := SaveSlotLimit(KindNScripter, f.at("Pscript")); got != 12 {
		t.Errorf("pscript.dat = %d, want 12", got)
	}

	writeText(t, f.at("Sec/nscr_sec.dat"), string(encodeNScripterSecXOR(
		"*define\nsavenumber 20\ngame\n*start\nsavefileexist %0,1\nend\n")))
	if got := SaveSlotLimit(KindNScripter, f.at("Sec")); got != 20 {
		t.Errorf("nscr_sec.dat = %d, want 20", got)
	}

	writeText(t, f.at("UTF/0.utf"), "*define\ngame\n*start\nsystemcall save\nend\n")
	if got := SaveSlotLimit(KindNScripter, f.at("UTF")); got != 9 {
		t.Errorf("0.utf default = %d, want 9", got)
	}

	writeText(t, f.at("Priority/0.txt"), "*define\nsavenumber 5\ngame\n*start\nsavegame 0\nend\n")
	writeText(t, f.at("Priority/nscript.dat"), string(encodeNScripterXOR(
		"*define\nsavenumber 15\ngame\n*start\nsavegame 0\nend\n")))
	if got := SaveSlotLimit(KindNScripter, f.at("Priority")); got != 5 {
		t.Errorf("0.txt precedence = %d, want 5", got)
	}
}

func TestSaveSlotLimitNScripterUnknown(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("Comment/0.txt"), "*define\n; savenumber 99\ngame\n*start\nsavenumber 88\nsavegame 0\nend\n")
	if got := SaveSlotLimit(KindNScripter, f.at("Comment")); got != 9 {
		t.Errorf("commented/out-of-define savenumber = %d, want default 9", got)
	}

	writeText(t, f.at("BadLimit/0.txt"), "*define\nsavenumber 0\ngame\n*start\nsavegame 0\nend\n")
	if got := SaveSlotLimit(KindNScripter, f.at("BadLimit")); got != 0 {
		t.Errorf("invalid savenumber = %d, want 0", got)
	}

	writeText(t, f.at("NoSave/0.txt"), "*define\ngame\n*start\nend\n")
	if got := SaveSlotLimit(KindNScripter, f.at("NoSave")); got != 0 {
		t.Errorf("script without saving = %d, want 0", got)
	}
	if got := KindFromInstallDir(f.at("NoSave")); got != KindNScripter {
		t.Errorf("KindFromInstallDir NoSave = %q, want %q", got, KindNScripter)
	}

	writeText(t, f.at("Invalid/0.txt"), "ordinary text without define block\n")
	if got := SaveSlotLimit(KindNScripter, f.at("Invalid")); got != 0 {
		t.Errorf("plain text = %d, want 0", got)
	}
	if got := KindFromInstallDir(f.at("Invalid")); got != "" {
		t.Errorf("KindFromInstallDir Invalid = %q, want empty", got)
	}

	writeText(t, f.at("BadDat/nscript.dat"), "not a script")
	if got := SaveSlotLimit(KindNScripter, f.at("BadDat")); got != 0 {
		t.Errorf("invalid nscript.dat = %d, want 0", got)
	}
}
