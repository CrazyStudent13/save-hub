package scan

import "testing"

func TestSaveSlotLimitUnity(t *testing.T) {
	f := fake(t)
	f.put("Game/Example.exe")
	f.mkdir("DirOnly")
	f.mkdir("Empty")

	if got := SaveSlotLimit("unity", f.at("Game")); got != 0 {
		t.Errorf("unmapped unity game limit = %d, want 0", got)
	}
	if got := SaveSlotLimit("unity", ""); got != 0 {
		t.Errorf("missing install dir limit = %d, want 0", got)
	}

	old := unitySlotLimits
	defer func() { unitySlotLimits = old }()
	unitySlotLimits = map[string]int{"example.exe": 20}

	if got := SaveSlotLimit("unity", f.at("Game")); got != 20 {
		t.Errorf("mapped unity game limit = %d, want 20", got)
	}
	if got := SaveSlotLimit("", f.at("Game")); got != 20 {
		t.Errorf("mapped unity game empty kind limit = %d, want 20", got)
	}
	if got := SaveSlotLimit("unreal", f.at("Game")); got != 0 {
		t.Errorf("non unity kind limit = %d, want 0", got)
	}
	if got := SaveSlotLimit("unity", f.at("DirOnly")); got != 0 {
		t.Errorf("directory match limit = %d, want 0", got)
	}
}
