//go:build windows

package scan

import (
	"fmt"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

// newScanPrefsKey 建一个临时 HKCU 键并登记清理，避免污染真实的 Unity 游戏。
func newScanPrefsKey(t *testing.T, product string) (key, vendor string) {
	t.Helper()
	vendor = fmt.Sprintf("SaveHubScan%d", time.Now().UnixNano())
	key = `Software\` + vendor + `\` + product
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	k.Close()
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, key)
		_ = registry.DeleteKey(registry.CURRENT_USER, `Software\`+vendor)
	})
	return key, vendor
}

// 只有「注册表里有游戏进度值、LocalLow 里没有存档文件」的 Unity 游戏才挂 RegistryKey。
func TestUnityRegistryPrefsCandidate(t *testing.T) {
	f := fake(t)

	// 真正的注册表存档：LocalLow 里只有日志，进度全在注册表。
	key, vendor := newScanPrefsKey(t, "URJJ")
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]uint32{
		"Screenmanager Resolution Width_h182942802": 1920,
		"HP_h5862365": 42,
	} {
		if err := k.SetDWordValue(name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := k.SetBinaryValue("NextScene_h366211292", []byte("Scene02\x00")); err != nil {
		t.Fatal(err)
	}
	k.Close()
	f.put("LocalLow/" + vendor + "/URJJ/output_log.txt")

	// 只存音量、语言设置的 PlayerPrefs 不算存档。
	settingsKey, settingsVendor := newScanPrefsKey(t, "SettingsOnly")
	sk, err := registry.OpenKey(registry.CURRENT_USER, settingsKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := sk.SetDWordValue("language_h1730749655", 1); err != nil {
		t.Fatal(err)
	}
	if err := sk.SetDWordValue("BGMVolume_h749436677", 8); err != nil {
		t.Fatal(err)
	}
	sk.Close()
	f.put("LocalLow/" + settingsVendor + "/SettingsOnly/output_log.txt")

	// 本地有存档文件的（就算注册表里也有进度值），仍按文件存档处理。
	fileKey, fileVendor := newScanPrefsKey(t, "HasFileSave")
	fk, err := registry.OpenKey(registry.CURRENT_USER, fileKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := fk.SetDWordValue("HP_h5862365", 5); err != nil {
		t.Fatal(err)
	}
	fk.Close()
	f.put("LocalLow/" + fileVendor + "/HasFileSave/Player.log")
	f.put("LocalLow/" + fileVendor + "/HasFileSave/slot1.sav")

	// 已知的联机游戏：本地注册表里就算有像进度的值，也不当成存档。
	onlineKey, onlineVendor := newScanPrefsKey(t, "Naraka")
	ok, err := registry.OpenKey(registry.CURRENT_USER, onlineKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := ok.SetDWordValue("HP_h5862365", 1); err != nil {
		t.Fatal(err)
	}
	ok.Close()
	f.put("LocalLow/" + onlineVendor + "/Naraka/output_log.txt")

	cands := Scan(f.roots())

	c := f.find(cands, "LocalLow/"+vendor+"/URJJ")
	if c.RegistryKey != key {
		t.Errorf("RegistryKey = %q, want %q", c.RegistryKey, key)
	}
	if c.Kind != "unity" || !c.Trusted {
		t.Errorf("Kind = %q, Trusted = %v, want unity and trusted from the registry save", c.Kind, c.Trusted)
	}
	if c.InstallDir != "" || len(c.ExeNames) == 0 {
		t.Errorf("InstallDir = %q, ExeNames = %v", c.InstallDir, c.ExeNames)
	}

	if got := f.find(cands, "LocalLow/"+settingsVendor+"/SettingsOnly").RegistryKey; got != "" {
		t.Errorf("a settings-only PlayerPrefs key was taken as a save: %q", got)
	}
	if got := f.find(cands, "LocalLow/"+fileVendor+"/HasFileSave").RegistryKey; got != "" {
		t.Errorf("a game with local save files got RegistryKey %q", got)
	}
	if got := f.find(cands, "LocalLow/"+onlineVendor+"/Naraka").RegistryKey; got != "" {
		t.Errorf("a known online game got RegistryKey %q", got)
	}
}
