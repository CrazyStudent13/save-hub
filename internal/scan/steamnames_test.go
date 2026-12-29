package scan

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"
)

func TestSteamShardIndex(t *testing.T) {
	cases := map[uint32]byte{
		1876890: 0x6d, // 在真实 Steam 缓存里确认过的分片
		1174180: 0x9b,
		271590:  0xf4,
	}
	for appID, want := range cases {
		if got := steamShardIndex(appID); got != want {
			t.Errorf("steamShardIndex(%d) = 0x%02x, want 0x%02x", appID, got, want)
		}
	}
}

func TestSteamLocalizedNamesFromShard(t *testing.T) {
	dir := t.TempDir()
	appID := uint32(1876890)
	names := map[string]string{
		"schinese": "逸剑风云决",
		"english":  "Wandering Sword",
		"tchinese": "逸劍風雲決",
	}
	shard := filepath.Join(dir, "appcache", "appinfo", fmt.Sprintf("appinfo_%02x.vdf", steamShardIndex(appID)))
	if err := os.MkdirAll(filepath.Dir(shard), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shard, makeSteamShard(appID, names), 0o644); err != nil {
		t.Fatal(err)
	}

	got := SteamLocalizedNames(dir, []string{strconv.FormatUint(uint64(appID), 10), "not-a-number", ""})
	namesGot, ok := got[strconv.FormatUint(uint64(appID), 10)]
	if !ok || len(namesGot) != len(names) {
		t.Fatalf("SteamLocalizedNames = %v, want %v", got, names)
	}
	for lang, title := range names {
		if namesGot[lang] != title {
			t.Errorf("language %s = %q, want %q", lang, namesGot[lang], title)
		}
	}
}

func TestSteamLocalizedNamesUsesChineseCommonName(t *testing.T) {
	dir := t.TempDir()
	appID := uint32(1506980)
	shard := filepath.Join(dir, "appcache", "appinfo", fmt.Sprintf("appinfo_%02x.vdf", steamShardIndex(appID)))
	if err := os.MkdirAll(filepath.Dir(shard), 0o755); err != nil {
		t.Fatal(err)
	}
	data := makeSteamShardWithDefaultName(appID, "葬花·暗黑桃花源", map[string]string{
		"english": "Lay a Beauty to Rest",
	})
	if err := os.WriteFile(shard, data, 0o644); err != nil {
		t.Fatal(err)
	}

	got := SteamLocalizedNames(dir, []string{strconv.FormatUint(uint64(appID), 10)})
	names := got[strconv.FormatUint(uint64(appID), 10)]
	if names["schinese"] != "葬花·暗黑桃花源" {
		t.Errorf("schinese = %q, want the Chinese common/name", names["schinese"])
	}
	if names["english"] != "Lay a Beauty to Rest" {
		t.Errorf("english = %q, want the name_localized title", names["english"])
	}
}

func TestSteamLocalizedNamesIgnoresNonChineseCommonName(t *testing.T) {
	dir := t.TempDir()
	appID := uint32(1876890)
	shard := filepath.Join(dir, "appcache", "appinfo", fmt.Sprintf("appinfo_%02x.vdf", steamShardIndex(appID)))
	if err := os.MkdirAll(filepath.Dir(shard), 0o755); err != nil {
		t.Fatal(err)
	}
	data := makeSteamShardWithDefaultName(appID, "Sample Game", map[string]string{
		"english": "Sample Game",
	})
	if err := os.WriteFile(shard, data, 0o644); err != nil {
		t.Fatal(err)
	}

	got := SteamLocalizedNames(dir, []string{strconv.FormatUint(uint64(appID), 10)})
	names := got[strconv.FormatUint(uint64(appID), 10)]
	if _, ok := names["schinese"]; ok {
		t.Errorf("schinese should stay empty for an English common/name, got %q", names["schinese"])
	}
}

// makeSteamShard 造一份最小的 appinfo_XX.vdf：一个 App、一个 common/name_localized 对象。
func makeSteamShard(appID uint32, names map[string]string) []byte {
	return makeSteamShardWithDefaultName(appID, "", names)
}

func makeSteamShardWithDefaultName(appID uint32, defaultName string, names map[string]string) []byte {
	langs := make([]string, 0, len(names))
	for lang := range names {
		langs = append(langs, lang)
	}
	sort.Strings(langs)
	keys := append([]string{"appinfo", "common", "name_localized"}, langs...)
	if defaultName != "" {
		keys = append(keys, "name")
	}
	keyIndex := make(map[string]uint32, len(keys))
	for i, key := range keys {
		keyIndex[key] = uint32(i)
	}

	var vdf bytes.Buffer
	key := func(k string) {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], keyIndex[k])
		vdf.Write(b[:])
	}
	vdf.WriteByte(0) // ChildObject appinfo
	key("appinfo")
	vdf.WriteByte(0) // ChildObject common
	key("common")
	if defaultName != "" {
		vdf.WriteByte(1) // String
		key("name")
		vdf.WriteString(defaultName)
		vdf.WriteByte(0)
	}
	vdf.WriteByte(0) // ChildObject name_localized
	key("name_localized")
	for _, lang := range langs {
		vdf.WriteByte(1) // String
		key(lang)
		vdf.WriteString(names[lang])
		vdf.WriteByte(0)
	}
	vdf.Write([]byte{8, 8, 8, 8}) // name_localized、common、root 对象和根结束标记

	entry := make([]byte, 20+vdf.Len())
	copy(entry[20:], vdf.Bytes())

	index := make([]byte, 16)
	binary.LittleEndian.PutUint32(index[0:4], appID)
	binary.LittleEndian.PutUint32(index[8:12], uint32(len(entry)))

	var table bytes.Buffer
	for _, k := range keys {
		table.WriteString(k)
		table.WriteByte(0)
	}

	header := make([]byte, 44)
	put := func(off int, v uint32) { binary.LittleEndian.PutUint32(header[off:off+4], v) }
	put(0, 0x0756442A) // appinfo v42
	put(4, 1)
	put(8, uint32(steamShardIndex(appID)))
	put(12, 256)
	put(16, 1) // app count
	put(20, uint32(len(index)))
	put(24, uint32(len(keys)))
	put(28, uint32(table.Len()))
	put(32, uint32(len(entry)))

	out := append(header, index...)
	out = append(out, table.Bytes()...)
	out = append(out, entry...)
	return out
}
