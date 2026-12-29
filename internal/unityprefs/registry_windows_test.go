//go:build windows

package unityprefs

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func newPrefsTestKey(t *testing.T, product string) (key, vendor string) {
	t.Helper()
	vendor = fmt.Sprintf("SaveHubTest%d", time.Now().UnixNano())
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

func readTestValues(t *testing.T, key string) []Value {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	values, err := readAllValues(k)
	if err != nil {
		t.Fatal(err)
	}
	return values
}

func TestRegistryDeleteRefusesUnsafeKey(t *testing.T) {
	for _, key := range []string{"", "Software", `Software\Microsoft\SaveHub`, `Software\Vendor`} {
		if err := Delete(key); err == nil {
			t.Errorf("Delete(%q) should be refused", key)
		}
	}
}

func TestRegistryFindAndInspect(t *testing.T) {
	product := "UnityGame"
	key, vendor := newPrefsTestKey(t, product)
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.SetDWordValue("Screenmanager Resolution Width_h182942802", 1920); err != nil {
		t.Fatal(err)
	}
	if err := k.SetDWordValue("HP_h5862365", 42); err != nil {
		t.Fatal(err)
	}
	k.Close()

	gotKey, ok := Find(vendor, product)
	if !ok || gotKey != key {
		t.Fatalf("Find(%q, %q) = (%q, %v), want (%q, true)", vendor, product, gotKey, ok, key)
	}
	info, err := Inspect(key)
	if err != nil || !info.Present || info.Values != 2 || info.Bytes == 0 || info.Modified.IsZero() {
		t.Errorf("Inspect = %+v, %v", info, err)
	}

	settingsKey, settingsVendor := newPrefsTestKey(t, "SettingsOnly")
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
	if got, ok := Find(settingsVendor, "SettingsOnly"); ok {
		t.Errorf("Find on a settings-only key = %q, true, want false", got)
	}

	info, err = Inspect(`Software\SaveHubMissing\Absent`)
	if err != nil || info.Present {
		t.Errorf("Inspect missing key = %+v, %v; want absent and no error", info, err)
	}
}

func TestRegistrySnapshotRoundTrip(t *testing.T) {
	key, _ := newPrefsTestKey(t, "UnityGame")
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.SetDWordValue("HP_h5862365", 42); err != nil {
		t.Fatal(err)
	}
	if err := k.SetBinaryValue("NextScene_h366211292", []byte("Scene02\x00")); err != nil {
		t.Fatal(err)
	}
	if err := k.SetStringValue("Greeting_h111", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := k.SetQWordValue("Big_h222", 123456789); err != nil {
		t.Fatal(err)
	}
	k.Close()
	before := readTestValues(t, key)
	wantLen := map[string]int{
		"HP_h5862365":          4,
		"NextScene_h366211292": 8,
		"Greeting_h111":        12, // UTF-16 的 "hello" 加上结尾的 0
		"Big_h222":             8,
	}
	if len(before) != len(wantLen) {
		t.Fatalf("read %d values, want %d: %+v", len(before), len(wantLen), before)
	}
	for _, v := range before {
		if len(v.Data) != wantLen[v.Name] {
			t.Errorf("value %q read %d bytes, want %d", v.Name, len(v.Data), wantLen[v.Name])
		}
	}

	dir := t.TempDir()
	if err := WriteSnapshot(key, dir); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(dir, SnapshotFileName)); err != nil || info.Size() == 0 {
		t.Fatalf("snapshot file = %v, %v", info, err)
	}

	k, err = registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.SetDWordValue("HP_h5862365", 7); err != nil {
		t.Fatal(err)
	}
	if err := k.DeleteValue("NextScene_h366211292"); err != nil {
		t.Fatal(err)
	}
	if err := k.SetDWordValue("Added_h999", 1); err != nil {
		t.Fatal(err)
	}
	k.Close()

	if err := RestoreSnapshot(key, dir); err != nil {
		t.Fatal(err)
	}
	if got := readTestValues(t, key); !reflect.DeepEqual(got, before) {
		t.Errorf("after restore values = %+v, want %+v", got, before)
	}

	// 键整个没了也能从备份重建。
	if err := registry.DeleteKey(registry.CURRENT_USER, key); err != nil {
		t.Fatal(err)
	}
	if err := RestoreSnapshot(key, dir); err != nil {
		t.Fatal(err)
	}
	if got := readTestValues(t, key); !reflect.DeepEqual(got, before) {
		t.Errorf("after restoring a missing key, values = %+v, want %+v", got, before)
	}
}
