package scan

import "testing"

func TestSaveSlotLimitUnreal(t *testing.T) {
	f := fake(t)
	f.put("Wandering/JH.exe")
	f.put("WanderingShipping/JH-Win64-Shipping.exe")
	f.put("WanderingNested/Wandering_Sword/Binaries/Win64/JH-Win64-Shipping.exe")
	f.put("OtherUnreal/UE4Game.exe")
	f.mkdir("Empty")

	for _, dir := range []string{"Wandering", "WanderingShipping", "WanderingNested"} {
		if got := SaveSlotLimit("unreal", f.at(dir)); got != 30 {
			t.Errorf("%s limit = %d, want 30", dir, got)
		}
		if got := SaveSlotLimit("", f.at(dir)); got != 30 {
			t.Errorf("%s empty kind limit = %d, want 30", dir, got)
		}
	}
	if got := SaveSlotLimit("unreal", f.at("OtherUnreal")); got != 0 {
		t.Errorf("other Unreal game limit = %d, want 0", got)
	}
	if got := SaveSlotLimit("unity", f.at("Wandering")); got != 0 {
		t.Errorf("non Unreal kind limit = %d, want 0", got)
	}
	if got := SaveSlotLimit("unreal", f.at("Empty")); got != 0 {
		t.Errorf("empty dir limit = %d, want 0", got)
	}
	if got := SaveSlotLimit("unreal", ""); got != 0 {
		t.Errorf("missing install dir limit = %d, want 0", got)
	}
}
