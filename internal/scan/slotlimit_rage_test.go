package scan

import "testing"

func TestSaveSlotLimitRAGE(t *testing.T) {
	f := fake(t)
	f.put("Gta5/GTA5.exe")
	f.put("Gta5Enhanced/GTA5_Enhanced.exe")
	f.put("Rdr2/RDR2.exe")
	f.put("Rdr2Launcher/PlayRDR2.exe")
	f.put("Gta4/GTAIV.exe")
	f.put("RpfOnly/common.rpf")
	f.mkdir("Empty")

	for _, dir := range []string{"Gta5", "Gta5Enhanced", "Rdr2", "Rdr2Launcher"} {
		if got := SaveSlotLimit("rage", f.at(dir)); got != 15 {
			t.Errorf("%s limit = %d, want 15", dir, got)
		}
		if got := SaveSlotLimit("", f.at(dir)); got != 15 {
			t.Errorf("%s empty kind limit = %d, want 15", dir, got)
		}
	}
	if got := SaveSlotLimit("rage", f.at("Gta4")); got != 0 {
		t.Errorf("GTA IV limit = %d, want 0", got)
	}
	if got := SaveSlotLimit("rage", f.at("RpfOnly")); got != 0 {
		t.Errorf("RPF only limit = %d, want 0", got)
	}
	if got := SaveSlotLimit("unity", f.at("Rdr2")); got != 0 {
		t.Errorf("non RAGE kind limit = %d, want 0", got)
	}
	if got := SaveSlotLimit("rage", f.at("Empty")); got != 0 {
		t.Errorf("empty dir limit = %d, want 0", got)
	}
	if got := SaveSlotLimit("rage", ""); got != 0 {
		t.Errorf("missing install dir limit = %d, want 0", got)
	}
}
