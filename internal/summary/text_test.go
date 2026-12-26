package summary

import (
	"strconv"
	"strings"
	"testing"
)

func TestTextFileINIWithSections(t *testing.T) {
	data := []byte("; 存档\n[Player]\nname = Alice\nhp=30\n gold : 1250.5 \ndead=false\n\n[World]\nday = 12\n")
	root, format, ok := parseTextFile(data)
	if !ok || format != FormatINI {
		t.Fatalf("ok=%v format=%q, want ini", ok, format)
	}
	if root.Kind != Object || root.Count != 2 {
		t.Fatalf("root = %s count=%d, want two sections", root.Kind, root.Count)
	}
	player := find(t, root, "Player")
	if player.Kind != Object || player.Count != 4 {
		t.Fatalf("Player = %s count=%d", player.Kind, player.Count)
	}
	cases := map[string]struct{ kind, value string }{
		"name": {Text, "Alice"}, "hp": {Scalar, "30"}, "gold": {Scalar, "1250.5"}, "dead": {Scalar, "false"},
	}
	for _, c := range player.Children {
		want := cases[c.Name]
		if c.Kind != want.kind || c.Value != want.value {
			t.Errorf("%s = %s %q, want %s %q", c.Name, c.Kind, c.Value, want.kind, want.value)
		}
	}
	if got := find(t, root, "World").Count; got != 1 {
		t.Errorf("World has %d fields, want 1", got)
	}
	// 小节收起时的一句话：前几个「键 值」。
	if got := player.Preview; got != "name Alice, hp 30, gold 1250.5, dead false" {
		t.Errorf("Player preview = %q", got)
	}
}

func TestTextFileKeyValueWithoutSections(t *testing.T) {
	root, format, ok := parseTextFile([]byte("money=10\ndays=3\n"))
	if !ok || format != FormatINI || root.Count != 2 {
		t.Fatalf("ok=%v format=%q count=%d", ok, format, root.Count)
	}
	if got := find(t, root, "money").Value; got != "10" {
		t.Errorf("money = %q", got)
	}
}

func TestTextFilePlainLines(t *testing.T) {
	var b strings.Builder
	b.WriteString("这是一段说明文字。\n第二行没有等号。\n")
	total := 2
	for i := 0; i < MaxLines+5; i++ {
		b.WriteString("第 ")
		b.WriteString(strconv.Itoa(i + 1))
		b.WriteString(" 行\n")
		total++
	}
	b.WriteString("\n\n") // 结尾的空行不算内容
	root, format, ok := parseTextFile([]byte(b.String()))
	if !ok || format != FormatText {
		t.Fatalf("ok=%v format=%q, want text", ok, format)
	}
	if root.Kind != Text || root.Count != total || root.More != total-MaxLines {
		t.Errorf("kind=%s count=%d more=%d, want %d lines with %d hidden", root.Kind, root.Count, root.More, total, total-MaxLines)
	}
	if n := strings.Count(root.Value, "\n"); n != MaxLines {
		t.Errorf("value has %d lines, want %d", n, MaxLines)
	}
}

// 日志里也满篇是「名字: 内容」，但那不是配置式存档，该按纯文本给。
func TestTextFileLogsAreNotINI(t *testing.T) {
	// Unity 的 Player.log：键值行里夹着大段别的话，偶有一行 [……]。
	unity := "Mono path[0] = 'E:/game/Managed'\nInitialize engine version: 2022.3.43f1\n" +
		"[Subsystems] Discovering subsystems at path E:/game/Data/UnitySubsystems\n" +
		"    Version:  Direct3D 11.0 [level 11.1]\n    Renderer: NVIDIA GeForce RTX 3060 Ti\n    VRAM: 8024 MB\n" +
		"Begin MonoManager ReloadAssembly\n- Loaded All Assemblies, in  0.163 seconds\n[ line 13036508]\n" +
		"Unloading 5 Unused Serialized files (Serialized files now loaded: 8)\nTotal: 16.9063 ms (FindLiveObjects: 0.11 ms)\n"
	// 虚幻引擎的日志：几乎每行都是 键: 值，但键翻来覆去就那几个。
	ue := strings.Repeat("LogInit: Build: 1.1.1525091.1525091\nLogPakFile: Initializing PakPlatformFile\nLogInit: Net CL: 1\n", 20)
	// 一行一条 JSON、网页标签、样式表：里面的冒号看着像键值，其实不是。
	jsonLines := "(s)|{\"appid\":\"cac2f940\",\"userid\":\"424ab3cd\"}\n(g)|2\n(2)|{\"type\":\"analytics.deviceInfo.v2\",\"msg\":{\"ts\":1738}\n"
	markup := "<!DOCTYPE html>\n<html lang=\"zh\">\n<head>\n<meta charset=\"utf-8\">\n<style>\n    body { margin: 0; }\n    .title { color: #333; }\n</style>\n"
	for name, data := range map[string]string{"unity": unity, "unreal": ue, "json lines": jsonLines, "markup": markup} {
		if _, format, ok := parseTextFile([]byte(data)); !ok || format != FormatText {
			t.Errorf("%s log: ok=%v format=%q, want plain text", name, ok, format)
		}
	}
	// 真正的配置式存档：小节里的键带下标，看着很像日志，其实个个不同。
	ini := "[inv]\n" + strings.Repeat("inv[0,1]=\"0.000000\"\n", 1) + "inv[1,1]=\"1.000000\"\ninv[1,2]=\"4.000000\"\n"
	if _, format, _ := parseTextFile([]byte(ini)); format != FormatINI {
		t.Errorf("indexed keys: format=%q, want ini", format)
	}
}

func TestTextFileEncodings(t *testing.T) {
	// 带 BOM 的 UTF-16。
	utf16le := []byte{0xFF, 0xFE}
	for _, r := range "money=10\ndays=3\n" {
		utf16le = append(utf16le, byte(r), 0)
	}
	if _, format, ok := parseTextFile(utf16le); !ok || format != FormatINI {
		t.Errorf("UTF-16 with BOM: ok=%v format=%q", ok, format)
	}
	// 不带 BOM、以英文为主的 UTF-16。
	if _, format, ok := parseTextFile(utf16le[2:]); !ok || format != FormatINI {
		t.Errorf("UTF-16 without BOM: ok=%v format=%q", ok, format)
	}
	// 中文 UTF-8 的纯文本。
	if _, format, ok := parseTextFile([]byte("第一章\n雪山之旅\n")); !ok || format != FormatText {
		t.Errorf("Chinese UTF-8: ok=%v format=%q", ok, format)
	}
}

// 整篇是 base64 这类编码数据：虽然每个字节都能当文字读，但不是给人读的，按认不出处理。
func TestTextFileEncodedBlobIsNotPlainText(t *testing.T) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	blob := strings.Repeat(alphabet, 12) // 768 个字符
	// 一整行的。
	if _, _, ok := parseTextFile([]byte(blob)); ok {
		t.Error("one long base64 line should not be summarized as plain text")
	}
	if res := Parse([]byte(blob), false); res.Root != nil || res.Format != "" || res.Note == "" {
		t.Errorf("Parse(base64) = format %q root %v note %q, want unknown format with a note", res.Format, res.Root, res.Note)
	}
	// 折成多行、末行带填充的也一样。
	var wrapped strings.Builder
	for i := 0; i < len(blob); i += 76 {
		wrapped.WriteString(blob[i:min(i+76, len(blob))])
		wrapped.WriteString("\n")
	}
	wrapped.WriteString("SGVsbG8=")
	if _, _, ok := parseTextFile([]byte(wrapped.String())); ok {
		t.Error("wrapped base64 should not be summarized as plain text")
	}
	// 全是数字的 hex 串。
	if _, _, ok := parseTextFile([]byte(strings.Repeat("0123456789abcdef", 20))); ok {
		t.Error("a long hex blob should not be summarized as plain text")
	}
}

// 正常文字里夹一段长串（网址、令牌）或者整段中文没有空格，都还是纯文本。
func TestTextFileReadableTextWithLongTokensStaysText(t *testing.T) {
	prose := "已连接服务器。\n令牌：" + strings.Repeat("A", 300) + "\n正在等待其它玩家…\n" +
		strings.Repeat("这是一段可以读的说明文字，不是编码数据。\n", 20)
	if _, format, ok := parseTextFile([]byte(prose)); !ok || format != FormatText {
		t.Errorf("prose with a token: ok=%v format=%q, want plain text", ok, format)
	}
	cn := strings.Repeat("这是一段没有空格的说明文字，标点也算正常。", 30)
	if _, format, ok := parseTextFile([]byte(cn)); !ok || format != FormatText {
		t.Errorf("Chinese without spaces: ok=%v format=%q, want plain text", ok, format)
	}
	// 配置式文件里一个字段的值是长编码串，配置还是配置，不该整份丢掉。
	var b strings.Builder
	b.WriteString("[save]\nblob=")
	for i := 0; i < 768; i += 64 {
		b.WriteString(strings.Repeat("A", 64))
	}
	b.WriteString("\nname=Bob\n")
	if _, format, ok := parseTextFile([]byte(b.String())); !ok || format != FormatINI {
		t.Errorf("ini with an encoded value: ok=%v format=%q, want ini", ok, format)
	}
}

func TestTextFileRejectsBinary(t *testing.T) {
	if _, _, ok := parseTextFile([]byte{0, 1, 2, 3, 0xFF, 0xFE, 0x00, 0x80}); ok {
		t.Error("binary with NUL bytes must not be text")
	}
	if _, _, ok := parseTextFile([]byte("abc\x00def")); ok {
		t.Error("NUL inside means it is not text")
	}
	if _, _, ok := parseTextFile(nil); ok {
		t.Error("empty input")
	}
	// 大半是控制字符的。
	junk := make([]byte, 0, 400)
	for i := 0; i < 100; i++ {
		junk = append(junk, 1, 2, 3, 'a')
	}
	if _, _, ok := parseTextFile(junk); ok {
		t.Error("mostly control characters must not be text")
	}
}
