package summary

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// ---------- 构造合成的 KSD / TJS / 图片 ----------

func tjsUTF16LE(s string, bom bool) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 0, len(units)*2+2)
	if bom {
		out = append(out, 0xFF, 0xFE)
	}
	for _, u := range units {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

func zlibBytes(raw []byte) []byte {
	var b bytes.Buffer
	zw := zlib.NewWriter(&b)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	return b.Bytes()
}

// ksdWithRaw 用现成的解压后字节拼一个和真实文件一样的头：
// 魔数、0xFE、压缩长度（uint64 LE）、解压长度（uint64 LE）、zlib 流。
func ksdWithRaw(raw []byte) []byte {
	packed := zlibBytes(raw)
	out := make([]byte, 0, 21+len(packed))
	out = append(out, ksdMagic...)
	out = append(out, 0xFE)
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], uint64(len(packed)))
	out = append(out, n[:]...)
	binary.LittleEndian.PutUint64(n[:], uint64(len(raw)))
	out = append(out, n[:]...)
	out = append(out, packed...)
	return out
}

func ksdBytes(tjs string) []byte {
	return ksdWithRaw(tjsUTF16LE(tjs, false))
}

// sampleKSDSave 是一份结构接近真实存档的合成 TJS：历史、core 里的大块字段、章节、时间、
// 路线标记都有，还带十六进制浮点、void、转义和尾逗号。
func sampleKSDSave() string {
	return `(const) %[
 "history" => (const) [
  (const) %[ "plaintext" => "旧对话一", "text" => "旧对话一\n" ],
  (const) %[ "plaintext" => "旧对话二", "text" => "旧对话二\n" ]
 ],
 "core" => (const) %[
  "renderMsg" => (const) %[ "testMode" => 0, "langStore" => void ],
  "historyData" => (const) %[
   "data" => (const) [
    (const) %[ "plaintext" => "第一句", "text" => "第一句译文\n" ],
    (const) %[ "plaintext" => "第二句", "text" => "第二句译文\n" ],
    (const) %[ "plaintext" => "第三句", "text" => "第三句译文\n" ]
   ]
  ],
  "foreMessageLayers" => (const) [
   (const) %[ "visible" => 1 ]
  ],
  "backMessageLayers" => (const) [
   (const) %[ "visible" => 0 ]
  ],
  "se" => (const) [ (const) %[ "volume" => 100 ] ],
  "bgm" => (const) %[ "enable" => 1 ],
  "autoface" => (const) %[ "autoShow" => 1 ],
  "mainConductor" => (const) %[ "curLine" => 42, "callStack" => (const) [ ] ],
  "movies" => (const) [ (const) %[ "mode" => 3 ] ],
  "currentPageName" => (const) [
   "chapter　4-2",
   "chapter　4-2",
   "chapter　5-1",
   "chapter　4-2"
  ],
  "playTime" => 1857000,
  "storeTime" => 1700992859000,
  "bookMarkInfo" => (const) %[
   "textlang" => "cn",
   "lastText" => "尽管如此，比起在被子上翻来覆去的时候能冷静一些去思考了。"
  ],
  "actualChSpeed" => 0x1.9000000000000p4 /* 25 */,
  "cursorPointed" => void,
  "enabled" => true,
  "escaped" => "引号\"反斜杠\\换行\n制表\t\x41\u4e2d\'",
  "negative" => -2,
  "fraction" => 1.5,
  "scenePlayer" => (const) %[
   "historyOfStore" => (const) [ 0, 107, 3450 ],
   "histories" => (const) [
    (const) %[ "num" => 107, "scene" => "001・アーサー王.ks*com_part_1:2", "title" => (const) [ "chapter　1-1" ] ],
    (const) %[ "num" => 3450, "scene" => "102・芳乃.ks*yos_part_2:2", "title" => (const) [ "chapter　4-2" ] ]
   ],
   "point" => 1215,
   "scene" => "102・芳乃－告白ver1.03.ks*yos_part_2:2"
  ],
  "label" => "label value"
 ],
 "user" => (const) %[
  "flagA" => 1,
  "yos" => 2,
  "mur" => 1,
  "selectInfos" => (const) [
   (const) %[ "text" => "选项一", "language" => (const) [ void, (const) %[ "text" => "选项一" ] ] ]
  ],
  "currentChartPos" => "s102*yos_part_2"
 ],
 "id" => "{AA3F539A-1AA9-4B78-BA55-66C8363C6F07}"
]`
}

func tinyBMP(width, height, bpp int) []byte {
	row := ((width*bpp + 31) / 32) * 4
	pixels := row * height
	if height < 0 {
		pixels = row * -height
	}
	b := make([]byte, 54+pixels)
	b[0], b[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(b[2:6], uint32(len(b)))
	binary.LittleEndian.PutUint32(b[10:14], 54)
	binary.LittleEndian.PutUint32(b[14:18], 40)
	binary.LittleEndian.PutUint32(b[18:22], uint32(int32(width)))
	binary.LittleEndian.PutUint32(b[22:26], uint32(int32(height)))
	binary.LittleEndian.PutUint16(b[26:28], 1)
	binary.LittleEndian.PutUint16(b[28:30], uint16(bpp))
	binary.LittleEndian.PutUint32(b[30:34], 0) // BI_RGB
	binary.LittleEndian.PutUint32(b[34:38], uint32(pixels))
	for i := 54; i < len(b); i++ {
		b[i] = byte(i)
	}
	return b
}

func pngChunk(typ string, data []byte) []byte {
	b := make([]byte, 12+len(data))
	binary.BigEndian.PutUint32(b[0:4], uint32(len(data)))
	copy(b[4:8], typ)
	copy(b[8:8+len(data)], data)
	return b // CRC 这里不校验，留 0 即可
}

func tinyPNG() []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], 1)
	binary.BigEndian.PutUint32(ihdr[4:8], 1)
	ihdr[8], ihdr[9] = 8, 2
	out := append([]byte{}, pngSignature...)
	out = append(out, pngChunk("IHDR", ihdr)...)
	out = append(out, pngChunk("IDAT", []byte{0x78, 0x9c, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01})...)
	out = append(out, pngChunk("IEND", nil)...)
	return out
}

// ---------- 测试用的小工具 ----------

func ksdChild(t *testing.T, n *Node, path ...string) *Node {
	t.Helper()
	cur := n
	for _, name := range path {
		if cur == nil || cur.Kind != Object {
			t.Fatalf("没有对象可以找 %q（当前 %v）", name, cur)
		}
		cur = childNode(cur, name)
		if cur == nil {
			t.Fatalf("找不到字段 %q（路径 %v）", name, path)
		}
	}
	return cur
}

func topChildNames(n *Node) []string {
	if n == nil {
		return nil
	}
	out := make([]string, 0, len(n.Children))
	for _, c := range n.Children {
		out = append(out, c.Name)
	}
	return out
}

func collectKSDScalars(n *Node, out *[]string) {
	if n == nil {
		return
	}
	switch n.Kind {
	case Scalar, Text:
		*out = append(*out, n.Value)
	}
	*out = append(*out, n.Preview)
	for i := range n.Children {
		collectKSDScalars(&n.Children[i], out)
	}
}

func countNodes(n *Node) int {
	if n == nil {
		return 0
	}
	total := 1
	for i := range n.Children {
		total += countNodes(&n.Children[i])
	}
	return total
}

func briefString(brief []Brief) string {
	var parts []string
	for _, b := range brief {
		if b.Kind == List || b.Kind == Object {
			parts = append(parts, b.Name+"="+strconv.Itoa(b.Count)+"项")
		} else {
			parts = append(parts, b.Name+"="+b.Value)
		}
	}
	return strings.Join(parts, "；")
}

// ---------- 测试 ----------

func TestParseKSDStandaloneAndOrganize(t *testing.T) {
	res := Parse(ksdBytes(sampleKSDSave()), false)
	if res.Format != FormatKSD {
		t.Fatalf("format = %q, want %q (note %q)", res.Format, FormatKSD, res.Note)
	}
	if res.Root == nil || res.Root.Kind != Object {
		t.Fatalf("root = %+v", res.Root)
	}
	wantTop := []string{"chapter", "playTime", "storeTime", "savedAt", "lastText", "currentChartPos", "scene", "user", "id", "core", "history"}
	if got := topChildNames(res.Root); !reflect.DeepEqual(got, wantTop) {
		t.Errorf("top-level fields = %v, want %v", got, wantTop)
	}
	if res.Root.Count != len(wantTop) {
		t.Errorf("root.Count = %d, want %d", res.Root.Count, len(wantTop))
	}

	wantSaved := time.UnixMilli(1700992859000).Local().Format("2006-01-02 15:04:05")
	checks := map[string]string{
		"chapter":         "chapter 4-2 / chapter 5-1",
		"playTime":        "1857000",
		"storeTime":       "1700992859000",
		"savedAt":         wantSaved,
		"lastText":        "尽管如此，比起在被子上翻来覆去的时候能冷静一些去思考了。",
		"currentChartPos": "s102*yos_part_2",
		"scene":           "102・芳乃－告白ver1.03.ks*yos_part_2:2",
		"id":              "{AA3F539A-1AA9-4B78-BA55-66C8363C6F07}",
	}
	for name, want := range checks {
		n := ksdChild(t, res.Root, name)
		if n.Value != want {
			t.Errorf("%s = %q, want %q", name, n.Value, want)
		}
	}

	// user：路线标记排前面，选项信息还留着。
	user := ksdChild(t, res.Root, "user")
	if got := topChildNames(user); len(got) < 3 || got[0] != "currentChartPos" || got[1] != "yos" || got[2] != "mur" {
		t.Errorf("user children = %v, want route markers first", got)
	}
	if n := ksdChild(t, user, "yos"); n.Value != "2" {
		t.Errorf("user.yos = %q", n.Value)
	}
	if n := ksdChild(t, user, "selectInfos"); n.Kind != List || n.Count != 1 {
		t.Errorf("user.selectInfos = %+v", n)
	}

	// core：裁剪掉引擎/对话杂项，剩下的字段里先放 bookmark 和当前场景。
	core := ksdChild(t, res.Root, "core")
	if got := topChildNames(core); len(got) < 2 || got[0] != "bookMarkInfo" || got[1] != "scenePlayer" {
		t.Errorf("core children = %v, want bookMarkInfo and scenePlayer first", got)
	}
	for _, dropped := range []string{"renderMsg", "foreMessageLayers", "backMessageLayers", "se", "bgm", "autoface", "mainConductor", "movies", "currentPageName", "playTime", "storeTime"} {
		if childNode(core, dropped) != nil {
			t.Errorf("core should not list %q after organizing", dropped)
		}
	}
	if n := ksdChild(t, core, "actualChSpeed"); n.Value != "0x1.9000000000000p4" {
		t.Errorf("hex float = %q", n.Value)
	}
	if n := ksdChild(t, core, "cursorPointed"); n.Kind != Scalar || n.Value != "void" {
		t.Errorf("void = %+v", n)
	}
	if n := ksdChild(t, core, "enabled"); n.Value != "true" {
		t.Errorf("true = %q", n.Value)
	}
	if n := ksdChild(t, core, "negative"); n.Value != "-2" {
		t.Errorf("negative = %q", n.Value)
	}
	if n := ksdChild(t, core, "fraction"); n.Value != "1.5" {
		t.Errorf("fraction = %q", n.Value)
	}
	if n := ksdChild(t, core, "label"); n.Value != "label value" {
		t.Errorf("field after trimmed blocks = %q, want it kept (budget not eaten)", n.Value)
	}
	if n := ksdChild(t, core, "escaped"); n.Value != `引号"反斜杠\换行 制表 A中'` {
		t.Errorf("escaped = %q", n.Value)
	}

	histData := ksdChild(t, core, "historyData")
	if histData.Kind != List || histData.Count != 3 || histData.More != 3 || len(histData.Children) != 0 {
		t.Errorf("historyData = %+v, want count-only list of 3", histData)
	}
	if !strings.Contains(histData.Preview, "对话历史") {
		t.Errorf("historyData preview = %q", histData.Preview)
	}
	sp := ksdChild(t, core, "scenePlayer")
	if got := topChildNames(sp); !reflect.DeepEqual(got, []string{"scene", "point", "histories", "historyOfStore"}) {
		t.Errorf("scenePlayer children = %v", got)
	}
	if n := ksdChild(t, sp, "point"); n.Value != "1215" {
		t.Errorf("scenePlayer.point = %q", n.Value)
	}
	for _, name := range []string{"histories", "historyOfStore"} {
		n := ksdChild(t, sp, name)
		if len(n.Children) != 0 || n.Count == 0 {
			t.Errorf("scenePlayer.%s = %+v, want count-only", name, n)
		}
	}
	if n := ksdChild(t, sp, "histories"); n.Count != 2 {
		t.Errorf("scenePlayer.histories.Count = %d", n.Count)
	}
	if n := ksdChild(t, sp, "historyOfStore"); n.Count != 3 {
		t.Errorf("scenePlayer.historyOfStore.Count = %d", n.Count)
	}
	hist := ksdChild(t, res.Root, "history")
	if hist.Kind != List || hist.Count != 2 || len(hist.Children) != 0 {
		t.Errorf("top-level history = %+v, want count-only list of 2", hist)
	}

	// 大块对话和场景历史的内容不应出现在树的任何值或预览里。
	var values []string
	collectKSDScalars(res.Root, &values)
	joined := strings.Join(values, "\n")
	for _, hidden := range []string{"旧对话", "第一句", "第二句", "第三句", "001・アーサー王", "102・芳乃.ks"} {
		if strings.Contains(joined, hidden) {
			t.Errorf("trimmed dialogue/scene %q leaked into the summary", hidden)
		}
	}
	if strings.Contains(joined, "chapter　1-1") {
		t.Errorf("trimmed history title leaked into the summary")
	}

	// 概况：六个手工挑的字段；剩下五个字段在「全部内容」里。
	wantBrief := []Brief{
		{Name: "chapter", Kind: Text, Value: "chapter 4-2 / chapter 5-1"},
		{Name: "playTime", Kind: Scalar, Value: "1857000"},
		{Name: "storeTime", Kind: Scalar, Value: "1700992859000"},
		{Name: "savedAt", Kind: Text, Value: wantSaved},
		{Name: "lastText", Kind: Text, Value: "尽管如此，比起在被子上翻来覆去的时候能冷静一些去思考了。"},
		{Name: "currentChartPos", Kind: Text, Value: "s102*yos_part_2"},
	}
	if !reflect.DeepEqual(res.Brief, wantBrief) {
		t.Errorf("brief = %s\nwant  %s", briefString(res.Brief), briefString(wantBrief))
	}
	if res.Hidden != res.Root.Count-len(res.Brief) || res.Hidden != 5 {
		t.Errorf("hidden = %d, want 5 (root fields %d - brief %d)", res.Hidden, res.Root.Count, len(res.Brief))
	}
	if !strings.Contains(res.Note, "KSD") || !strings.Contains(res.Note, "对话历史") || strings.Contains(res.Note, "不完整") {
		t.Errorf("note = %q", res.Note)
	}
	if n := countNodes(res.Root); n >= MaxNodes {
		t.Errorf("node count = %d, should be far below MaxNodes", n)
	}
}

// historyData 和 history 再大也只留条数，不能把预算吃光，后面的 core 字段要照常解析。
func TestKSDHugeHistoryDoesNotEatBudget(t *testing.T) {
	var b strings.Builder
	b.WriteString(`(const) %[ "history" => (const) [`)
	for i := 0; i < 21000; i++ {
		b.WriteString(`(const) %[ "text" => "旧对话" ],`)
	}
	b.WriteString(`], "core" => (const) %[ "historyData" => (const) %[ "data" => (const) [`)
	for i := 0; i < 21000; i++ {
		b.WriteString(`(const) %[ "plaintext" => "对白", "text" => "对白译文\n" ],`)
	}
	b.WriteString(`] ], "currentPageName" => (const) [ "chapter　9-9" ], "playTime" => 42, "storeTime" => 1700992859000, "label" => "后面的字段" ], "user" => (const) %[ "yos" => 3 ], "id" => "x" ]`)
	root, note, trimmed := parseTJS(b.String())
	if root == nil {
		t.Fatalf("parseTJS failed: %s", note)
	}
	if !trimmed {
		t.Errorf("trimmed = false, want true")
	}
	res := Parse(ksdBytes(b.String()), false)
	if res.Format != FormatKSD || res.Root == nil {
		t.Fatalf("format=%q root=%v note=%q", res.Format, res.Root, res.Note)
	}
	if n := ksdChild(t, res.Root, "history"); n.Count != 21000 || len(n.Children) != 0 {
		t.Errorf("history = %+v, want count-only 21000", n)
	}
	core := ksdChild(t, res.Root, "core")
	if n := ksdChild(t, core, "historyData"); n.Count != 21000 || len(n.Children) != 0 {
		t.Errorf("historyData = %+v, want count-only 21000", n)
	}
	if n := ksdChild(t, res.Root, "chapter"); n.Value != "chapter 9-9" {
		t.Errorf("chapter = %q", n.Value)
	}
	if n := ksdChild(t, res.Root, "playTime"); n.Value != "42" {
		t.Errorf("playTime = %q", n.Value)
	}
	if n := ksdChild(t, core, "label"); n.Value != "后面的字段" {
		t.Errorf("core.label = %q, want field after huge histories kept", n.Value)
	}
	if n := ksdChild(t, res.Root, "user", "yos"); n.Value != "3" {
		t.Errorf("user.yos = %q", n.Value)
	}
	if n := countNodes(res.Root); n >= MaxNodes/10 {
		t.Errorf("node count = %d, want tree small (history not expanded)", n)
	}
}

func TestKSDTolerantParsing(t *testing.T) {
	t.Run("unknown value keeps earlier fields", func(t *testing.T) {
		tjs := `(const) %[ "core" => (const) %[ "currentPageName" => (const) [ "chapter　3-1" ], "playTime" => 123, "bad" => @@, "storeTime" => 456 ], "id" => "x" ]`
		res := Parse(ksdBytes(tjs), false)
		if res.Format != FormatKSD || res.Root == nil {
			t.Fatalf("format=%q root=%v note=%q", res.Format, res.Root, res.Note)
		}
		if n := ksdChild(t, res.Root, "chapter"); n.Value != "chapter 3-1" {
			t.Errorf("chapter = %q", n.Value)
		}
		if n := ksdChild(t, res.Root, "playTime"); n.Value != "123" {
			t.Errorf("playTime = %q", n.Value)
		}
		// 这里 core 里只剩被提到顶层的字段，整理后 core 本身可以没有；关键是坏标记后面的
		// storeTime / user / id 都还没被读到。
		if childNode(res.Root, "storeTime") != nil || childNode(res.Root, "user") != nil || childNode(res.Root, "id") != nil {
			t.Errorf("fields after the bad token should not be parsed: %v", topChildNames(res.Root))
		}
		if !strings.Contains(res.Note, "KSD") || !strings.Contains(res.Note, "摘要可能不完整") {
			t.Errorf("note = %q", res.Note)
		}
	})
	t.Run("missing closing bracket", func(t *testing.T) {
		tjs := `(const) %[ "core" => (const) %[ "currentPageName" => (const) [ "chapter　3-2" ], "playTime" => 456`
		res := Parse(ksdBytes(tjs), false)
		if res.Format != FormatKSD || res.Root == nil {
			t.Fatalf("format=%q root=%v note=%q", res.Format, res.Root, res.Note)
		}
		if n := ksdChild(t, res.Root, "chapter"); n.Value != "chapter 3-2" {
			t.Errorf("chapter = %q", n.Value)
		}
		if n := ksdChild(t, res.Root, "playTime"); n.Value != "456" {
			t.Errorf("playTime = %q", n.Value)
		}
		if !strings.Contains(res.Note, "不完整") {
			t.Errorf("note = %q", res.Note)
		}
	})
	t.Run("unterminated comment", func(t *testing.T) {
		tjs := `(const) %[ "core" => (const) %[ "currentPageName" => (const) [ "chapter　3-3" ], "playTime" => 1 /* 注释没结束`
		res := Parse(ksdBytes(tjs), false)
		if res.Format != FormatKSD || res.Root == nil {
			t.Fatalf("format=%q root=%v note=%q", res.Format, res.Root, res.Note)
		}
		if n := ksdChild(t, res.Root, "chapter"); n.Value != "chapter 3-3" {
			t.Errorf("chapter = %q", n.Value)
		}
		if !strings.Contains(res.Note, "注释") || !strings.Contains(res.Note, "摘要可能不完整") {
			t.Errorf("note = %q", res.Note)
		}
	})
	t.Run("truncated zlib stream", func(t *testing.T) {
		blob := ksdBytes(sampleKSDSave())
		res := Parse(blob[:len(blob)-12], false)
		if res.Format != FormatKSD || res.Root == nil {
			t.Fatalf("format=%q root=%v note=%q", res.Format, res.Root, res.Note)
		}
		if !strings.Contains(res.Note, "不完整") {
			t.Errorf("note = %q", res.Note)
		}
		// 已经解出来的开头仍然可用。
		if n := ksdChild(t, res.Root, "chapter"); !strings.Contains(n.Value, "4-2") {
			t.Errorf("chapter = %q", n.Value)
		}
	})
	t.Run("header only and truncated header", func(t *testing.T) {
		for _, data := range [][]byte{ksdMagic, ksdBytes(sampleKSDSave())[:12]} {
			res := Parse(data, true)
			if res.Format == FormatKSD {
				t.Errorf("format = ksd for a truncated header (note %q)", res.Note)
			}
			if res.Note == "" {
				t.Errorf("truncated header should explain itself")
			}
		}
	})
	t.Run("magic with garbage", func(t *testing.T) {
		data := append(append([]byte{}, ksdMagic...), []byte("this is not zlib data at all")...)
		res := Parse(data, false)
		if res.Format == FormatKSD {
			t.Errorf("format = ksd for garbage after magic (note %q)", res.Note)
		}
	})
}

func TestKSDFromBMP(t *testing.T) {
	payload := ksdBytes(sampleKSDSave())
	cases := []struct {
		name string
		bmp  []byte
	}{
		{"24-bit 2x2", tinyBMP(2, 2, 24)},
		{"32-bit 3x2", tinyBMP(3, 2, 32)},
		{"24-bit top-down", tinyBMP(2, -2, 24)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data := append(append([]byte{}, c.bmp...), payload...)
			res := Parse(data, false)
			if res.Format != FormatKSD || res.Root == nil {
				t.Fatalf("format=%q root=%v note=%q", res.Format, res.Root, res.Note)
			}
			if n := ksdChild(t, res.Root, "chapter"); n.Value != "chapter 4-2 / chapter 5-1" {
				t.Errorf("chapter = %q", n.Value)
			}
		})
	}
	t.Run("zero padding after pixels", func(t *testing.T) {
		data := append([]byte{}, tinyBMP(2, 2, 24)...)
		data = append(data, 0, 0, 0)
		data = append(data, payload...)
		if res := Parse(data, false); res.Format != FormatKSD {
			t.Fatalf("format = %q, note %q; want ksd", res.Format, res.Note)
		}
	})
	t.Run("no payload", func(t *testing.T) {
		if res := Parse(tinyBMP(2, 2, 24), false); res.Format == FormatKSD {
			t.Errorf("plain BMP recognized as ksd")
		}
	})
	t.Run("truncated BMP", func(t *testing.T) {
		bmp := tinyBMP(4, 4, 24)
		// 头都不完整
		if res := Parse(bmp[:30], false); res.Format == FormatKSD {
			t.Errorf("30-byte BMP recognized as ksd")
		}
		// 像素数据少一截（头说还有更多像素）
		if res := Parse(bmp[:len(bmp)-2], false); res.Format == FormatKSD {
			t.Errorf("BMP with missing pixels recognized as ksd")
		}
		// 像素被截掉一个字节后再接 KSD：按头算出的结尾对不上魔数，不能认。
		data := append(append([]byte{}, bmp[:len(bmp)-1]...), payload...)
		if res := Parse(data, false); res.Format == FormatKSD {
			t.Errorf("BMP with shifted KSD recognized as ksd (note %q)", res.Note)
		}
	})
}

func TestKSDFromPNG(t *testing.T) {
	png := tinyPNG()
	payload := ksdBytes(sampleKSDSave())
	t.Run("pixels followed by KSD", func(t *testing.T) {
		data := append(append([]byte{}, png...), payload...)
		res := Parse(data, false)
		if res.Format != FormatKSD || res.Root == nil {
			t.Fatalf("format=%q root=%v note=%q", res.Format, res.Root, res.Note)
		}
		if n := ksdChild(t, res.Root, "chapter"); n.Value != "chapter 4-2 / chapter 5-1" {
			t.Errorf("chapter = %q", n.Value)
		}
	})
	t.Run("no IEND", func(t *testing.T) {
		// 去掉最后的 IEND 块再接 KSD：走不到 IEND，不能认。
		broken := append(append([]byte{}, png[:len(png)-12]...), payload...)
		if res := Parse(broken, false); res.Format == FormatKSD {
			t.Errorf("PNG without IEND recognized as ksd")
		}
	})
	t.Run("truncated signature", func(t *testing.T) {
		if res := Parse(png[:5], false); res.Format == FormatKSD {
			t.Errorf("truncated PNG recognized as ksd")
		}
	})
	t.Run("IEND followed by garbage", func(t *testing.T) {
		data := append(append([]byte{}, png...), []byte("not a ksd payload")...)
		if res := Parse(data, false); res.Format == FormatKSD {
			t.Errorf("PNG with non-KSD tail recognized as ksd")
		}
	})
}

// zlib 流只要在开头 64 字节里就能找到；解压内容是 UTF-16LE，带不带 BOM 都行。
func TestKSDZlibOffsetAndBOM(t *testing.T) {
	tjs := `(const) %[ "core" => (const) %[ "currentPageName" => (const) [ "chapter　7-1" ], "playTime" => 99 ], "id" => "x" ]`
	raw := tjsUTF16LE(tjs, false)
	packed := zlibBytes(raw)

	// 魔数后面直接跟 zlib（+4）。
	data := append(append([]byte{}, ksdMagic...), packed...)
	if res := Parse(data, false); res.Format != FormatKSD {
		t.Fatalf("zlib at +4: format=%q note=%q", res.Format, res.Note)
	} else if n := ksdChild(t, res.Root, "chapter"); n.Value != "chapter 7-1" {
		t.Errorf("chapter = %q", n.Value)
	}

	// 魔数 + 8 字节别的头 + zlib（+12）。
	data = append([]byte{}, ksdMagic...)
	data = append(data, 0, 0, 0, 0, 0, 0, 0, 0)
	data = append(data, packed...)
	if res := Parse(data, false); res.Format != FormatKSD {
		t.Fatalf("zlib at +12: format=%q note=%q", res.Format, res.Note)
	}

	// UTF-16LE BOM。
	if res := Parse(ksdWithRaw(tjsUTF16LE(tjs, true)), false); res.Format != FormatKSD {
		t.Fatalf("UTF-16LE BOM: format=%q note=%q", res.Format, res.Note)
	}

	// 直接是 UTF-8 的 TJS 也兼容。
	if res := Parse(ksdWithRaw([]byte(tjs)), false); res.Format != FormatKSD {
		t.Fatalf("UTF-8 TJS: format=%q note=%q", res.Format, res.Note)
	}
}

// 不是存档结构的 KSD（设置文件、解锁表）原样展开，不硬套存档整理，也不说裁了什么。
func TestKSDNonSaveStructure(t *testing.T) {
	tjs := `(const) %[ "autoModePageWait" => 2000, "bgm" => (const) %[ "enable" => 1 ], "userChSpeed" => 0x1.9000000000000p4 /* 25 */, "consoleVisible" => void ]`
	res := Parse(ksdBytes(tjs), false)
	if res.Format != FormatKSD || res.Root == nil {
		t.Fatalf("format=%q root=%v note=%q", res.Format, res.Root, res.Note)
	}
	if got := topChildNames(res.Root); !reflect.DeepEqual(got, []string{"autoModePageWait", "bgm", "userChSpeed", "consoleVisible"}) {
		t.Errorf("top-level = %v, want original settings fields", got)
	}
	if childNode(res.Root, "chapter") != nil || childNode(res.Root, "core") != nil {
		t.Errorf("non-save KSD should not get save fields")
	}
	if res.Note != "已解开 KSD 压缩" {
		t.Errorf("note = %q, want plain unpacked note", res.Note)
	}
	if n := ksdChild(t, res.Root, "userChSpeed"); n.Value != "0x1.9000000000000p4" {
		t.Errorf("userChSpeed = %q", n.Value)
	}
}

// (const) 是可选的（字典和数组都不写也行），尾逗号也接受。
func TestKSDConstOptionalAndTrailingComma(t *testing.T) {
	tjs := `%[ "core" => %[ "currentPageName" => [ "chapter　2-2", ], "playTime" => 9, ], "id" => "z", ]`
	res := Parse(ksdBytes(tjs), false)
	if res.Format != FormatKSD || res.Root == nil {
		t.Fatalf("format=%q root=%v note=%q", res.Format, res.Root, res.Note)
	}
	if n := ksdChild(t, res.Root, "chapter"); n.Value != "chapter 2-2" {
		t.Errorf("chapter = %q", n.Value)
	}
	if n := ksdChild(t, res.Root, "playTime"); n.Value != "9" {
		t.Errorf("playTime = %q", n.Value)
	}
	// 根直接是数组也认。
	res = Parse(ksdBytes(`[ 1, 2, 3, ]`), false)
	if res.Format != FormatKSD || res.Root == nil || res.Root.Kind != List || res.Root.Count != 3 {
		t.Fatalf("root list: format=%q root=%+v note=%q", res.Format, res.Root, res.Note)
	}
}

// 嵌套再深也要在 MaxDepth 处停下，不能把整棵树建出来。
func TestKSDDeeplyNestedStaysBounded(t *testing.T) {
	const depth = 100
	tjs := strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth)
	res := Parse(ksdBytes(tjs), false)
	if res.Format != FormatKSD || res.Root == nil {
		t.Fatalf("format=%q root=%v note=%q", res.Format, res.Root, res.Note)
	}
	n, levels := res.Root, 0
	for n != nil && n.Kind == List && len(n.Children) > 0 {
		levels++
		n = &n.Children[0]
	}
	if levels > MaxDepth {
		t.Errorf("tree has %d nested lists, want at most MaxDepth (%d)", levels, MaxDepth)
	}
	if n == nil || n.Kind != List || n.Value != "…" {
		t.Errorf("deepest node = %+v, want a placeholder", n)
	}
}

// TestRealKSD 用本机真实文件看一眼（只读、只打印、不做断言）：
//
//	SAVEHUB_REAL_KSD=<KSD 文件或目录> go test ./internal/summary -run RealKSD -v
func TestRealKSD(t *testing.T) {
	root := os.Getenv("SAVEHUB_REAL_KSD")
	if root == "" {
		t.Skip("set SAVEHUB_REAL_KSD=<file or dir> to inspect real KSD saves")
	}
	info, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	if info.IsDir() {
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext == ".bmp" || ext == ".png" || ext == ".ksd" {
				files = append(files, filepath.Join(root, e.Name()))
			}
		}
	} else {
		files = []string{root}
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		res := Parse(data, false)
		t.Logf("%s (%d 字节) → 格式 %q；%s", filepath.Base(path), len(data), res.Format, res.Note)
		if len(res.Brief) > 0 {
			t.Logf("概况（隐藏 %d 个字段）：%s", res.Hidden, briefString(res.Brief))
		}
		if res.Root != nil {
			t.Logf("大纲：\n%s", outline(*res.Root, 0))
		}
	}
}
