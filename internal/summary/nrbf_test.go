package summary

import (
	"encoding/binary"
	"strings"
	"testing"
)

// nbfw 按字节拼出 BinaryFormatter 的输出，给测试当样本。
type nbfw struct {
	b []byte
	// 按 Unity 自带的老实现写。它和规范有三处不一样：自定义类的类名后面多一个库名编号，
	// 一维的 BinaryArray 也写维数，小数是 8 个字节的数而不是字符串。
	mono bool
}

func newWriter() *nbfw  { return &nbfw{} }
func monoWriter() *nbfw { return &nbfw{mono: true} }

func (w *nbfw) tag(t byte) { w.b = append(w.b, t) }
func (w *nbfw) u8(v byte)  { w.b = append(w.b, v) }
func (w *nbfw) i32(v int32) {
	w.b = binary.LittleEndian.AppendUint32(w.b, uint32(v))
}

func (w *nbfw) str(s string) {
	n := len(s)
	for n >= 0x80 {
		w.b = append(w.b, byte(n)|0x80)
		n >>= 7
	}
	w.b = append(w.b, byte(n))
	w.b = append(w.b, s...)
}

// header 是 17 个字节的文件头：记录类型 0、最上面那个对象的编号 1、主版本号 1。
func (w *nbfw) header() {
	w.tag(0)
	w.i32(1)
	w.i32(-1)
	w.i32(1)
	w.i32(0)
}

func (w *nbfw) library(id int32, name string) {
	w.tag(recLibrary)
	w.i32(id)
	w.str(name)
}

type member struct {
	name string
	bt   byte
	info any // 基本类型是 byte，类是 string，其余 nil
}

// class 写一个带字段类型的类记录。withLibrary 为 true 时带上库名编号。
func (w *nbfw) class(withLibrary bool, id int32, name string, members ...member) {
	if withLibrary {
		w.tag(recClassTypesLib)
	} else {
		w.tag(recClassTypes)
	}
	w.i32(id)
	w.str(name)
	w.i32(int32(len(members)))
	for _, m := range members {
		w.str(m.name)
	}
	for _, m := range members {
		w.u8(m.bt)
	}
	for _, m := range members {
		switch x := m.info.(type) {
		case byte:
			w.u8(x)
		case string:
			w.str(x)
			if m.bt == btClass && w.mono {
				w.i32(2)
			}
		}
	}
	if withLibrary {
		w.i32(2)
	}
}

func (w *nbfw) classWithId(id, meta int32) {
	w.tag(recClassWithId)
	w.i32(id)
	w.i32(meta)
}

// prim 写一个定长基本类型的值。
func (w *nbfw) prim(t byte, v uint64) {
	switch primitiveBytes(t) {
	case 1:
		w.u8(byte(v))
	case 2:
		w.b = binary.LittleEndian.AppendUint16(w.b, uint16(v))
	case 4:
		w.b = binary.LittleEndian.AppendUint32(w.b, uint32(v))
	case 8:
		w.b = binary.LittleEndian.AppendUint64(w.b, v)
	}
}

// typedPrim 写一个装在 Object 里的基本值：类型编号加值。
func (w *nbfw) typedPrim(t byte, v uint64) {
	w.tag(recTypedPrimitive)
	w.u8(t)
	w.prim(t, v)
}

func (w *nbfw) ref(id int32) {
	w.tag(recRef)
	w.i32(id)
}

func (w *nbfw) string(id int32, s string) {
	w.tag(recString)
	w.i32(id)
	w.str(s)
}

func (w *nbfw) null() { w.tag(recNull) }

func (w *nbfw) nulls(n int) {
	w.tag(recNullMultiple)
	w.i32(int32(n))
}

// primArray 写一个一维基本类型数组：编号、个数、元素类型，然后是值。
func (w *nbfw) primArray(id int32, t byte, vals ...uint64) {
	w.tag(recArrayPrimitive)
	w.i32(id)
	w.i32(int32(len(vals)))
	w.u8(t)
	for _, v := range vals {
		w.prim(t, v)
	}
}

// objectArray 写一个 ArraySingleObject：每一项都是一条记录。
func (w *nbfw) objectArray(id int32, count int) {
	w.tag(recArrayObject)
	w.i32(id)
	w.i32(int32(count))
}

// rectArray 写一个多维的基本类型数组（BinaryArray）：各维长度、元素类型，然后是值。
func (w *nbfw) rectArray(id int32, t byte, lengths []int32, vals ...uint64) {
	w.tag(recArray)
	w.i32(id)
	w.u8(2) // 多维
	w.i32(int32(len(lengths)))
	for _, n := range lengths {
		w.i32(n)
	}
	w.u8(btPrimitiveArray)
	w.u8(t)
	for _, v := range vals {
		w.prim(t, v)
	}
}

func (w *nbfw) end() { w.tag(recEnd) }

// mixedSave 用两套写法都能拼的一份存档，把两套写法不一样的地方都用上：
// 一个自定义类的字段（对象用负编号，记在后面）、一个一维的 BinaryArray、一个小数。
func mixedSave(w *nbfw) []byte {
	w.header()
	w.library(2, "Assembly-CSharp")
	w.class(true, 1, "Game",
		member{"hero", btClass, "Hero"}, member{"grid", btObjectArray, nil}, member{"rate", btPrimitive, ptDecimal})
	w.ref(-7)
	w.tag(recArray)
	w.i32(2)
	w.u8(0) // 一维
	if w.mono {
		w.i32(1) // 维数：规范里一维的不写
	}
	w.i32(2)
	w.u8(btObject)
	w.string(3, "a")
	w.string(4, "b")
	if w.mono {
		w.b = binary.LittleEndian.AppendUint64(w.b, 1250)
	} else {
		w.str("12.5")
	}
	w.class(false, -7, "Hero", member{"hp", btPrimitive, ptInt32})
	w.prim(ptInt32, 30)
	w.end()
	return w.b
}

// 两套写法各读一遍，取能读到文件末尾的那个；读出来的内容一样（小数的写法本身不同，值就不同）。
func TestNRBFReadsBothTheSpecAndTheUnityRuntime(t *testing.T) {
	cases := map[string]struct {
		w    *nbfw
		rate string
	}{
		"spec":  {newWriter(), "12.5"},
		"unity": {monoWriter(), "1250"},
	}
	for name, c := range cases {
		res, ok := parseNRBF(mixedSave(c.w))
		if !ok || res.Note != "" {
			t.Errorf("%s: ok=%v note=%q, want a complete read", name, ok, res.Note)
			continue
		}
		hero := find(t, *res.Root, "hero")
		if hero.Value != "Hero" || find(t, hero, "hp").Value != "30" {
			t.Errorf("%s: hero = %q hp = %q, want Hero with hp 30", name, hero.Value, find(t, hero, "hp").Value)
		}
		if grid := find(t, *res.Root, "grid"); grid.Kind != List || grid.Preview != "a, b" {
			t.Errorf("%s: grid = %s preview=%q, want the list a, b", name, grid.Kind, grid.Preview)
		}
		if got := find(t, *res.Root, "rate").Value; got != c.rate {
			t.Errorf("%s: rate = %q, want %q", name, got, c.rate)
		}
	}
}

const (
	listInt = "System.Collections.Generic.List`1[[System.Int32, mscorlib, Version=4.0.0.0, Culture=neutral, PublicKeyToken=b77a5c561934e089]]"
)

// sampleSave 像一款 Unity 游戏的存档：几个数值，加一个 List<int>，列表在后面被引用。
func sampleSave(w *nbfw, extra []member, extraValues func()) []byte {
	w.header()
	w.library(2, "Assembly-CSharp, Version=0.0.0.0, Culture=neutral, PublicKeyToken=null")
	members := []member{
		{"money", btPrimitive, ptUInt32},
		{"days", btPrimitive, ptInt32},
		{"done", btPrimitive, ptBool},
		{"items", btSystemClass, listInt},
	}
	w.class(true, 1, "save_manager", append(members, extra...)...)
	w.prim(ptUInt32, 1234)
	w.prim(ptInt32, 70)
	w.prim(ptBool, 1)
	w.ref(3)
	extraValues()
	// 列表对象：真正的项在 _items 里，有效的只有前 _size 个。
	w.class(false, 3, listInt,
		member{"_items", btPrimitiveArray, ptInt32}, member{"_size", btPrimitive, ptInt32}, member{"_version", btPrimitive, ptInt32})
	w.ref(4)
	w.prim(ptInt32, 2)
	w.prim(ptInt32, 5)
	w.primArray(4, ptInt32, 10, 20, 99)
	return w.b
}

func find(t *testing.T, n Node, name string) Node {
	t.Helper()
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("没有字段 %q，有的是 %v", name, names(n.Children))
	return Node{}
}

func names(nodes []Node) string {
	var s []string
	for _, n := range nodes {
		s = append(s, n.Name)
	}
	return strings.Join(s, ", ")
}

// 像一款 Unity 游戏的存档：几个数值，加一个 List<int>，列表在后面被引用。
func TestNRBFSampleSave(t *testing.T) {
	w := newWriter()
	w.b = sampleSave(w, nil, func() {})
	w.end()

	res, ok := parseNRBF(w.b)
	if !ok {
		t.Fatal("认不出这是 BinaryFormatter 的输出")
	}
	if res.Note != "" {
		t.Errorf("完整读到了却还有说明：%q", res.Note)
	}
	root := res.Root
	if root.Kind != Object || root.Value != "save_manager" || root.Count != 4 {
		t.Errorf("root = %s %q count=%d, want object save_manager with 4 fields", root.Kind, root.Value, root.Count)
	}
	if got := find(t, *root, "money").Value; got != "1234" {
		t.Errorf("money = %q, want 1234", got)
	}
	if got := find(t, *root, "days").Value; got != "70" {
		t.Errorf("days = %q, want 70", got)
	}
	if got := find(t, *root, "done").Value; got != "true" {
		t.Errorf("done = %q, want true", got)
	}
	items := find(t, *root, "items")
	if items.Kind != List || items.Count != 2 || items.Preview != "10, 20" {
		t.Errorf("items = %s count=%d preview=%q, want a list of the first 2: 10, 20", items.Kind, items.Count, items.Preview)
	}
}

// 装在 Object 里的数字是「类型编号加值」的一条记录；空的就是一条 null。
func TestNRBFBoxedPrimitiveAndNull(t *testing.T) {
	w := newWriter()
	w.b = sampleSave(w, []member{{"boxed", btObject, nil}, {"notes", btObject, nil}}, func() {
		w.typedPrim(ptInt32, 77)
		w.null()
	})
	w.end()

	res, ok := parseNRBF(w.b)
	if !ok {
		t.Fatal("认不出这是 BinaryFormatter 的输出")
	}
	if res.Note != "" {
		t.Errorf("完整读到了却还有说明：%q", res.Note)
	}
	if got := find(t, *res.Root, "boxed").Value; got != "77" {
		t.Errorf("boxed = %q, want 77", got)
	}
	if got := find(t, *res.Root, "notes").Value; got != "null" {
		t.Errorf("notes = %q, want null", got)
	}
	if got := find(t, *res.Root, "items").Preview; got != "10, 20" {
		t.Errorf("items preview = %q, want 10, 20", got)
	}
}

// 最上面那个对象就是数组。
func TestNRBFRootArray(t *testing.T) {
	w := newWriter()
	w.header()
	w.primArray(1, ptInt32, 7, 8, 9)
	w.end()

	res, ok := parseNRBF(w.b)
	if !ok || res.Note != "" {
		t.Fatalf("ok=%v note=%q, want a complete read", ok, res.Note)
	}
	if res.Root.Kind != List || res.Root.Count != 3 || res.Root.Preview != "7, 8, 9" {
		t.Errorf("root = %s count=%d preview=%q, want the list 7, 8, 9", res.Root.Kind, res.Root.Count, res.Root.Preview)
	}
}

func TestNRBFRectangularArrayIsOneList(t *testing.T) {
	w := newWriter()
	w.header()
	w.library(2, "Assembly-CSharp")
	w.class(true, 1, "grid", member{"cells", btObjectArray, nil})
	w.rectArray(2, ptInt32, []int32{2, 2}, 1, 2, 3, 4)
	w.end()

	res, ok := parseNRBF(w.b)
	if !ok || res.Note != "" {
		t.Fatalf("ok=%v note=%q", ok, res.Note)
	}
	cells := find(t, *res.Root, "cells")
	if cells.Kind != List || cells.Count != 4 || cells.Preview != "1, 2, 3, 4" {
		t.Errorf("cells = %s count=%d preview=%q, want a list of 4", cells.Kind, cells.Count, cells.Preview)
	}
}

func TestNRBFNullsInMembers(t *testing.T) {
	w := newWriter()
	w.header()
	w.library(2, "Assembly-CSharp")
	w.class(true, 1, "bag", member{"a", btObject, nil}, member{"b", btObject, nil}, member{"c", btObject, nil}, member{"n", btPrimitive, ptInt32})
	w.null()
	w.nulls(2)
	w.prim(ptInt32, 5)
	w.end()

	res, ok := parseNRBF(w.b)
	if !ok || res.Note != "" {
		t.Fatalf("ok=%v note=%q", ok, res.Note)
	}
	for _, name := range []string{"a", "b", "c"} {
		if got := find(t, *res.Root, name).Value; got != "null" {
			t.Errorf("%s = %q, want null", name, got)
		}
	}
	if got := find(t, *res.Root, "n").Value; got != "5" {
		t.Errorf("n = %q, want 5", got)
	}
}

func TestNRBFDictionaryBecomesKeyedFields(t *testing.T) {
	const (
		dict = "System.Collections.Generic.Dictionary`2[[System.String, mscorlib, Version=4.0.0.0],[System.String, mscorlib, Version=4.0.0.0]]"
		pair = "System.Collections.Generic.KeyValuePair`2[[System.String, mscorlib, Version=4.0.0.0],[System.String, mscorlib, Version=4.0.0.0]]"
	)
	w := newWriter()
	w.header()
	w.library(2, "Assembly-CSharp")
	w.class(true, 1, "GameState", member{"names", btSystemClass, dict})
	w.ref(2)
	w.class(false, 2, dict,
		member{"Version", btPrimitive, ptInt32}, member{"Comparer", btObject, nil},
		member{"HashSize", btPrimitive, ptInt32}, member{"KeyValuePairs", btObjectArray, nil})
	w.prim(ptInt32, 2)
	w.null()
	w.prim(ptInt32, 3)
	w.ref(3)
	w.objectArray(3, 2)
	w.class(false, 4, pair, member{"key", btObject, nil}, member{"value", btObject, nil})
	w.string(5, "hero")
	w.string(6, "Alice")
	w.classWithId(7, 4)
	w.string(8, "home")
	w.string(9, "村子")
	w.end()

	res, ok := parseNRBF(w.b)
	if !ok || res.Note != "" {
		t.Fatalf("ok=%v note=%q", ok, res.Note)
	}
	named := find(t, *res.Root, "names")
	if named.Kind != Object || named.Count != 2 {
		t.Fatalf("names = %s count=%d, want an object with 2 entries", named.Kind, named.Count)
	}
	if got := find(t, named, "hero").Value; got != "Alice" {
		t.Errorf("hero = %q, want Alice", got)
	}
	if got := find(t, named, "home").Value; got != "村子" {
		t.Errorf("home = %q, want 村子", got)
	}
}

func TestNRBFHashtableBecomesKeyedFields(t *testing.T) {
	w := newWriter()
	w.header()
	w.library(2, "Assembly-CSharp")
	w.class(true, 1, "GameState", member{"stats", btSystemClass, "System.Collections.Hashtable"})
	w.ref(2)
	w.class(true, 2, "System.Collections.Hashtable",
		member{"Version", btPrimitive, ptInt32}, member{"Comparer", btObject, nil},
		member{"HashTableSize", btPrimitive, ptInt32}, member{"LoadFactor", btPrimitive, ptSingle},
		member{"Keys", btObjectArray, nil}, member{"Values", btObjectArray, nil})
	w.prim(ptInt32, 1)
	w.null()
	w.prim(ptInt32, 2)
	w.prim(ptSingle, 0x3f800000) // 1.0
	w.ref(3)
	w.ref(4)
	w.objectArray(3, 2)
	w.string(5, "gold")
	w.string(6, "level")
	w.objectArray(4, 2)
	w.typedPrim(ptInt32, 250)
	w.typedPrim(ptInt32, 7)
	w.end()

	res, ok := parseNRBF(w.b)
	if !ok || res.Note != "" {
		t.Fatalf("ok=%v note=%q", ok, res.Note)
	}
	stats := find(t, *res.Root, "stats")
	if got := find(t, stats, "gold").Value; got != "250" {
		t.Errorf("gold = %q, want 250", got)
	}
	if got := find(t, stats, "level").Value; got != "7" {
		t.Errorf("level = %q, want 7", got)
	}
}

// 文件被截断：前面的字段照样给，读不到的引用说明一下。
func TestNRBFTruncatedFileStillSummarizesTheStart(t *testing.T) {
	w := newWriter()
	w.b = sampleSave(w, nil, func() {})
	data := w.b[:len(w.b)-40] // 把后面的列表对象砍掉

	res, ok := parseNRBF(data)
	if !ok {
		t.Fatal("前面是读得出的，不该整个放弃")
	}
	if res.Note == "" {
		t.Error("没读到结尾，应该说明摘要可能不完整")
	}
	if got := find(t, *res.Root, "money").Value; got != "1234" {
		t.Errorf("money = %q, want 1234", got)
	}
	if got := find(t, *res.Root, "items").Value; got != "（引用）" {
		t.Errorf("items = %q, want a note that the list was not read", got)
	}
}

// 类只写了字段名、没写类型：认得出是这种文件，但值读不了，要如实说明。
func TestNRBFClassWithoutMemberTypesIsReported(t *testing.T) {
	w := newWriter()
	w.header()
	w.library(2, "Assembly-CSharp")
	w.tag(recClass)
	w.i32(1)
	w.str("save_manager")
	w.i32(2)
	w.str("money")
	w.str("days")
	w.i32(1234)
	w.i32(70)
	w.end()

	res, ok := parseNRBF(w.b)
	if !ok || res.Format != FormatNRBF {
		t.Fatalf("ok=%v format=%q, want it recognized as this format", ok, res.Format)
	}
	if res.Note == "" {
		t.Error("值读不了，应该说明摘要可能不完整")
	}
	if res.Root == nil || res.Root.Value != "save_manager" {
		t.Fatalf("root = %+v, want the class name at least", res.Root)
	}
	for _, name := range []string{"money", "days"} {
		if got := find(t, *res.Root, name).Value; got != "（没读到）" {
			t.Errorf("%s = %q, want a note that the value was not read", name, got)
		}
	}
}

func TestNRBFRejectsOtherBytes(t *testing.T) {
	if _, ok := parseNRBF([]byte{0, 1, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0xff, 0xff, 0xff, 0xff, 0x7f, 0x33}); ok {
		t.Error("random bytes with a similar header must not be taken for a serialized object")
	}
	if _, ok := parseNRBF([]byte("{\n  \"money\": 1\n}")); ok {
		t.Error("JSON is not BinaryFormatter output")
	}
	if _, ok := parseNRBF(nil); ok {
		t.Error("empty input")
	}
}

func TestShortName(t *testing.T) {
	cases := map[string]string{
		"save_manager":              "save_manager",
		"Game.Progression.SaveData": "SaveData",
		listInt:                     "List<int>",
		"System.Collections.Generic.Dictionary`2[[System.String, mscorlib, Version=4.0.0.0],[System.Boolean, mscorlib, Version=4.0.0.0]]": "Dictionary<string, bool>",
		"System.Collections.Generic.List`1[[System.Single, mscorlib, Version=4.0.0.0]]":                                                   "List<float>",
		"": "",
	}
	for full, want := range cases {
		if got := shortName(full); got != want {
			t.Errorf("shortName(%q) = %q, want %q", full, got, want)
		}
	}
}
