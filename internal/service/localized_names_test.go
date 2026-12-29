package service

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

func TestRefreshLoadsLocalizedNamesAndKeepsRename(t *testing.T) {
	f := newFixture(t)
	const appID = "1876890"
	install := filepath.Join(f.roots.Steam, "steamapps", "common", "SampleGame")
	f.write(filepath.Join(install, "SampleGame.exe"), "x")
	f.write(filepath.Join(f.roots.Steam, "steamapps", "appmanifest_"+appID+".acf"), `"AppState"
{
	"appid"		"1876890"
	"name"		"SampleGame"
	"installdir"	"SampleGame"
}
`)
	saveDir := filepath.Join(f.roots.LocalLow, "Studio", "SampleGame")
	f.write(filepath.Join(saveDir, "Player.log"), "log")
	f.write(filepath.Join(saveDir, "slot1.sav"), "v1")

	shard := []byte(makeLocalizedShard(1876890, map[string]string{
		"schinese": "示例游戏",
		"english":  "Sample Game",
	}))
	shardDir := filepath.Join(f.roots.Steam, "appcache", "appinfo")
	if err := os.MkdirAll(shardDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// AppID 1876890 的 Steam appinfo 分片号是 0x6d。
	if err := os.WriteFile(filepath.Join(shardDir, "appinfo_6d.vdf"), shard, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	g := f.byName("SampleGame")
	if g.LocalizedNames["schinese"] != "示例游戏" || g.LocalizedNames["english"] != "Sample Game" {
		t.Errorf("LocalizedNames = %v, want the titles from the local Steam cache", g.LocalizedNames)
	}
	if g.NameEdited {
		t.Error("a name straight from the scan should not be marked as user-edited")
	}
	if g.InfoSources[store.InfoFieldName] != store.InfoSourceSteam {
		t.Errorf("InfoSources = %v, want name from steam", g.InfoSources)
	}

	if err := f.svc.RenameGame(g.ID, "我的名字"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	g = f.get(g.ID)
	if g.Name != "我的名字" || !g.NameEdited {
		t.Errorf("renamed game = name %q edited %v, want 我的名字 and edited", g.Name, g.NameEdited)
	}
	if g.InfoSources[store.InfoFieldName] != store.InfoSourceManual {
		t.Errorf("InfoSources after rename = %v, want name from manual", g.InfoSources)
	}
}

func TestRefreshLinksSteamByInstallFolderAndUsesLocalizedNames(t *testing.T) {
	f := newFixture(t)
	const appID = "1876890"
	install := filepath.Join(f.roots.Steam, "steamapps", "common", "ShortName")
	f.write(filepath.Join(install, "ShortName.exe"), "x")
	f.write(filepath.Join(f.roots.Steam, "steamapps", "appmanifest_"+appID+".acf"), `"AppState"
{
	"appid"		"1876890"
	"name"		"商店全名"
	"installdir"	"ShortName"
}
`)
	saveDir := filepath.Join(f.roots.LocalLow, "Vendor", "ShortName")
	f.write(filepath.Join(saveDir, "Player.log"), "log")
	f.write(filepath.Join(saveDir, "slot1.sav"), "v1")

	shard := []byte(makeLocalizedShard(1876890, map[string]string{
		"schinese": "示例游戏",
		"english":  "Sample Game",
	}))
	shardDir := filepath.Join(f.roots.Steam, "appcache", "appinfo")
	if err := os.MkdirAll(shardDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shardDir, "appinfo_6d.vdf"), shard, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	g := f.byName("ShortName")
	if g.SteamAppID != appID {
		t.Errorf("SteamAppID = %q, want %q", g.SteamAppID, appID)
	}
	if g.Platform != "steam" {
		t.Errorf("Platform = %q, want steam", g.Platform)
	}
	if filepath.Clean(g.InstallDir) != filepath.Clean(install) {
		t.Errorf("InstallDir = %q, want %q", g.InstallDir, install)
	}
	if g.LocalizedNames["schinese"] != "示例游戏" {
		t.Errorf("schinese = %q, want 示例游戏", g.LocalizedNames["schinese"])
	}
}

func makeLocalizedShard(appID uint32, names map[string]string) []byte {
	langs := make([]string, 0, len(names))
	for lang := range names {
		langs = append(langs, lang)
	}
	sort.Strings(langs)
	keys := append([]string{"appinfo", "common", "name_localized"}, langs...)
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
	vdf.WriteByte(0)
	key("appinfo")
	vdf.WriteByte(0)
	key("common")
	vdf.WriteByte(0)
	key("name_localized")
	for _, lang := range langs {
		vdf.WriteByte(1)
		key(lang)
		vdf.WriteString(names[lang])
		vdf.WriteByte(0)
	}
	vdf.Write([]byte{8, 8, 8, 8})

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
	put(0, 0x0756442A)
	put(4, 1)
	put(8, 0x6d)
	put(12, 256)
	put(16, 1)
	put(20, uint32(len(index)))
	put(24, uint32(len(keys)))
	put(28, uint32(table.Len()))
	put(32, uint32(len(entry)))

	out := append(header, index...)
	out = append(out, table.Bytes()...)
	out = append(out, entry...)
	return out
}
