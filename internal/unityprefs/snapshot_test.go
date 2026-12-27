package unityprefs

import (
	"bytes"
	"strings"
	"testing"
)

func TestValidateKey(t *testing.T) {
	valid := []string{
		`Software\DefaultCompany\URJJ`,
		`SOFTWARE\Game Studio\Some Game`,
		`Software\Vendor\Product\Extra`,
	}
	for _, key := range valid {
		if err := ValidateKey(key); err != nil {
			t.Errorf("ValidateKey(%q) = %v, want nil", key, err)
		}
	}
	invalid := []string{
		"", `DefaultCompany\URJJ`, `Software\DefaultCompany`, `Software\\URJJ`,
		`Software\DefaultCompany\..\x`, `Software\Microsoft\Windows`, `Software\Policies\x`,
		`Software/DefaultCompany/URJJ`, `Software\DefaultCompany\`, `Software\a\..\b`,
	}
	for _, key := range invalid {
		if err := ValidateKey(key); err == nil {
			t.Errorf("ValidateKey(%q) = nil, want an error", key)
		}
	}
}

func TestLooksLikeUnityPrefs(t *testing.T) {
	game := []string{
		"Screenmanager Resolution Width_h182942802",
		"UnityGraphicsQuality_h1669003810",
		"AC_Uraroji_0_h3922765263",
		"HP_h5862365",
		"GameFlow_h509861177",
		"Event_Preg_h3247914198",
	}
	if !looksLikeUnityPrefs(game) {
		t.Error("a key with HP / GameFlow / event values should look like Unity game progress")
	}
	settingsOnly := [][]string{
		{"Screenmanager Stereo 3D_h1665754519", "Screenmanager Resolution Width_h182942802", "UnityGraphicsQuality_h1669003810"},
		{"language_h1730749655", "resoulution_h3110435262", "isfullscreen_h1265437280", "voice_h190134419", "soundeffect_h2591281521", "bgm_h193414829"},
		{"BGMVolume_h749436677", "VoiceVolume_h342823801", "SoundVolume_h4011478158", "IsWindow_h290846451", "LanguageCount_h2486343348", "ResulutionCount_h1955766578", "VerticalSyncCount_h2708873939"},
		{"Tutorial_SettingVisual_h3565880500", "Tutorial_Configurator_h1274999859", "Outer upperSwitch_h1411806412", "Outer skirtSwitch_h217784409", "Post effectHSelectorValue_h2270656444", "LanguageHSelectorValue_h3587191681", "Graphic qualityHSelectorValue_h3931849112"},
		{"audio_global_h50590663", "language_text_change_h1448997164", "PLDK_resourceSize_BundleManifest_h2603617890", "unity.player_session_count_h922449978"},
	}
	for i, names := range settingsOnly {
		if looksLikeUnityPrefs(names) {
			t.Errorf("settings-only set %d should not look like game progress: %v", i, names)
		}
	}
}

func TestUnityPrefSuffix(t *testing.T) {
	cases := []struct {
		name string
		base string
		ok   bool
	}{
		{"HP_h5862365", "HP", true},
		{"AC_Uraroji_0_h3922765263", "AC_Uraroji_0", true},
		{"_h123", "", false},
		{"NoHash", "", false},
		{"Name_h12x", "", false},
	}
	for _, tc := range cases {
		base, ok := unityPrefBase(tc.name)
		if base != tc.base || ok != tc.ok {
			t.Errorf("unityPrefBase(%q) = (%q, %v), want (%q, %v)", tc.name, base, ok, tc.base, tc.ok)
		}
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	key := `Software\Example Studio\Example Game`
	values := []Value{
		{Name: "Scene_h2", Type: 3, Data: []byte("Scene02\x00")},
		{Name: "HP_h1", Type: 4, Data: []byte{10, 0, 0, 0}},
		{Name: "Greeting_h3", Type: 1, Data: []byte("hello")},
	}
	data, err := encodeSnapshot(key, values)
	if err != nil {
		t.Fatal(err)
	}
	again, err := encodeSnapshot(key, []Value{values[1], values[2], values[0]})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, again) {
		t.Error("the snapshot JSON should be deterministic regardless of input order")
	}
	snap, err := decodeSnapshot(data)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Key != key || len(snap.Values) != 3 {
		t.Fatalf("decoded snapshot = %+v", snap)
	}
	if snap.Values[0].Name != "Greeting_h3" || snap.Values[1].Name != "HP_h1" || snap.Values[2].Name != "Scene_h2" {
		t.Errorf("values should be sorted by name, got %v", []string{snap.Values[0].Name, snap.Values[1].Name, snap.Values[2].Name})
	}
	want := map[string]Value{}
	for _, v := range values {
		want[v.Name] = v
	}
	for _, got := range snap.Values {
		w := want[got.Name]
		if got.Type != w.Type || !bytes.Equal(got.Data, w.Data) {
			t.Errorf("value %q = type %d data %v, want type %d data %v", got.Name, got.Type, got.Data, w.Type, w.Data)
		}
	}

	if _, err := decodeSnapshot([]byte(strings.Replace(string(data), `"version": 1`, `"version": 2`, 1))); err == nil {
		t.Error("a future snapshot version should be rejected")
	}
	if _, err := decodeSnapshot([]byte(strings.Replace(string(data), `"key": "Software\\Example Studio\\Example Game"`, `"key": "Software\\Microsoft\\Windows"`, 1))); err == nil {
		t.Error("a snapshot pointing at a protected registry key should be rejected")
	}
}
