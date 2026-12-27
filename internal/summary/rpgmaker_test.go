package summary

import (
	"bytes"
	"compress/zlib"
	"strings"
	"testing"
)

// 一段真实的 RPG Maker MV config.rpgsave（Base64 LZString）。
const rpgMVConfigFixture = "N4IghgNg7mCeDOARM8AWIBcAzS8CmANCAMYD2AtuWAHYAmASnuUwEZ4BOmOE+RLA5uQBqpCAFdmmAEwAGPv3gjxkjLKLMlEvNLkh8mlWpBV4AFw4HtGAIwyZAXyAAA=="

func TestParseRPGMakerMV(t *testing.T) {
	res := Parse([]byte(rpgMVConfigFixture), false)
	if res.Format != FormatRPGMaker || res.Root == nil {
		t.Fatalf("format=%q root=%v note=%q, want RPG Maker MV", res.Format, res.Root, res.Note)
	}
	if !strings.Contains(res.Note, "MV") {
		t.Errorf("note = %q, want MV mentioned", res.Note)
	}
	found := false
	for _, c := range res.Root.Children {
		if c.Name == "alwaysDash" || c.Name == "bgmVolume" {
			found = true
		}
	}
	if !found {
		t.Errorf("MV config JSON was not decoded into expected fields: %+v", res.Root.Children)
	}
	// 普通 Base64 文本不能误判成 RPG Maker 存档。
	if res := Parse([]byte("aGVsbG8gd29ybGQhISEh"), false); res.Format == FormatRPGMaker {
		t.Errorf("plain base64 misdetected as RPG Maker: %+v", res)
	}
}

// mzEncode 按 RPG Maker MZ 的写法：JSON → zlib → 每个字节当成一个 Latin-1 字符再写成 UTF-8。
func mzEncode(t *testing.T, jsonText string) []byte {
	t.Helper()
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	if _, err := zw.Write([]byte(jsonText)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for _, b := range z.Bytes() {
		sb.WriteRune(rune(b))
	}
	return []byte(sb.String())
}

func TestParseRPGMakerMZAndBrief(t *testing.T) {
	const js = `{"system":{"_framesOnSave":3600,"_battleCount":2,"_winCount":1,"_saveCount":4},` +
		`"actors":{"_data":[{"_name":"Hero","_level":5},{"_name":"Mage","_level":3}]},` +
		`"party":{"_gold":123,"_steps":45},"map":{"_mapId":7},"player":{"_x":8,"_y":6}}`
	res := Parse(mzEncode(t, js), false)
	if res.Format != FormatRPGMaker || res.Root == nil {
		t.Fatalf("format=%q root=%v note=%q, want RPG Maker MZ", res.Format, res.Root, res.Note)
	}
	if !strings.Contains(res.Note, "MZ") {
		t.Errorf("note = %q, want MZ mentioned", res.Note)
	}
	got := map[string]string{}
	for _, b := range res.Brief {
		got[b.Name] = b.Value
	}
	if got["playTime"] != "01:00" {
		t.Errorf("playTime = %q, want 01:00", got["playTime"])
	}
	if got["actors"] != "Hero Lv5、Mage Lv3" {
		t.Errorf("actors = %q", got["actors"])
	}
	if got["gold"] != "123" {
		t.Errorf("gold = %q", got["gold"])
	}
	if got["map"] != "7" {
		t.Errorf("map = %q", got["map"])
	}
	if got["battles"] != "2 场（胜 1）" {
		t.Errorf("battles = %q", got["battles"])
	}
}

// 原始 zlib 字节（没包 UTF-8）也要认。
func TestParseRPGMakerMZRawZlib(t *testing.T) {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write([]byte(`{"party":{"_gold":5}}`))
	zw.Close()
	res := Parse(z.Bytes(), false)
	if res.Format != FormatRPGMaker {
		t.Errorf("raw zlib RPG Maker save format = %q, want rpgmaker", res.Format)
	}
}
