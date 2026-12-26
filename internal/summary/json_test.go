package summary

import (
	"strconv"
	"strings"
	"testing"
)

func TestJSONKeepsKeyOrderAndTypes(t *testing.T) {
	data := []byte("{\n  \"money\": 1010261,\n  \"name\": \"Alice\",\n  \"done\": true,\n  \"note\": null,\n  \"ratio\": 0.5,\n  \"big\": 12345678901234567890\n}\n")
	root, _, ok := parseJSON(data)
	if !ok {
		t.Fatal("认不出 JSON")
	}
	if root.Kind != Object || root.Count != 6 {
		t.Fatalf("root = %s count=%d, want object with 6 fields", root.Kind, root.Count)
	}
	if got := names(root.Children); got != "money, name, done, note, ratio, big" {
		t.Errorf("order = %q, want the order in the file", got)
	}
	want := map[string]string{"money": "1010261", "name": "Alice", "done": "true", "note": "null", "ratio": "0.5", "big": "12345678901234567890"}
	for _, c := range root.Children {
		if c.Value != want[c.Name] {
			t.Errorf("%s = %q, want %q", c.Name, c.Value, want[c.Name])
		}
	}
	if root.Children[1].Kind != Text || root.Children[0].Kind != Scalar {
		t.Errorf("strings are text and numbers are scalar: %s, %s", root.Children[1].Kind, root.Children[0].Kind)
	}
}

func TestJSONNestedContainers(t *testing.T) {
	root, _, ok := parseJSON([]byte(`{"player":{"name":"Bob","hp":30},"bag":[{"id":1},{"id":2}],"tags":["a","b","c","d"]}`))
	if !ok {
		t.Fatal("认不出 JSON")
	}
	player := find(t, root, "player")
	if player.Kind != Object || player.Count != 2 || len(player.Children) != 2 {
		t.Errorf("player = %s count=%d, want an object with 2 fields", player.Kind, player.Count)
	}
	bag := find(t, root, "bag")
	if bag.Kind != List || bag.Count != 2 || bag.Preview != "对象, 对象" {
		t.Errorf("bag = %s count=%d preview=%q, want a list of 2 objects", bag.Kind, bag.Count, bag.Preview)
	}
	if hp := find(t, find(t, bag, ""), "id").Value; hp != "1" {
		t.Errorf("first item id = %q, want 1", hp)
	}
	tags := find(t, root, "tags")
	if tags.Preview != "a, b, c, d" {
		t.Errorf("tags preview = %q", tags.Preview)
	}
}

// 对象收起时也要看得出里面是什么：前几个「字段 值」，嵌套的只列字段名，长值截短。
func TestJSONObjectsGetAPreview(t *testing.T) {
	long := strings.Repeat("长", 40)
	root, _, ok := parseJSON([]byte(`{"player":{"name":"Bob","hp":30,"pet":{"kind":"cat"},"note":"","desc":"` + long + `","extra":1,"more":2}}`))
	if !ok {
		t.Fatal("认不出 JSON")
	}
	want := `name Bob, hp 30, pet, note "", desc ` + strings.Repeat("长", 30) + "…, extra 1 …"
	if got := find(t, root, "player").Preview; got != want {
		t.Errorf("player preview = %q, want %q", got, want)
	}
	if got := find(t, root, "player").Count; got != 7 {
		t.Errorf("player count = %d, want 7", got)
	}
}

func TestJSONLimitsLongListsAndStrings(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"long":"`)
	b.WriteString(strings.Repeat("很", 200))
	b.WriteString(`","list":[`)
	for i := 0; i < MaxChildren+10; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(i))
	}
	b.WriteString(`]}`)
	root, _, ok := parseJSON([]byte(b.String()))
	if !ok {
		t.Fatal("认不出 JSON")
	}
	list := find(t, root, "list")
	if list.Count != MaxChildren+10 || len(list.Children) != MaxChildren || list.More != 10 {
		t.Errorf("count=%d shown=%d more=%d, want %d total, %d shown, 10 more", list.Count, len(list.Children), list.More, MaxChildren+10, MaxChildren)
	}
	long := find(t, root, "long")
	if n := []rune(long.Value); len(n) != MaxString+1 || !strings.HasSuffix(long.Value, "…") {
		t.Errorf("long string has %d runes, want %d plus an ellipsis", len(n), MaxString+1)
	}
}

func TestJSONDeepNestingIsCapped(t *testing.T) {
	depth := MaxDepth + 6
	data := []byte(strings.Repeat("[", depth) + strings.Repeat("]", depth))
	root, _, ok := parseJSON(data)
	if !ok {
		t.Fatal("认不出 JSON")
	}
	n := root
	for d := 0; d < MaxDepth; d++ {
		if len(n.Children) != 1 {
			t.Fatalf("depth %d has %d children, want 1", d, len(n.Children))
		}
		n = n.Children[0]
	}
	if n.Value != "…" || len(n.Children) != 0 {
		t.Errorf("beyond MaxDepth the node should be a single placeholder, got value=%q children=%d", n.Value, len(n.Children))
	}
}

func TestJSONRejectsIncomplete(t *testing.T) {
	if _, _, ok := parseJSON([]byte(`{"a":1,`)); ok {
		t.Error("truncated JSON must not parse")
	}
	if _, _, ok := parseJSON([]byte(`{"a":1} trailing`)); ok {
		t.Error("trailing garbage must not parse")
	}
	if _, _, ok := parseJSON([]byte("")); ok {
		t.Error("empty input")
	}
}

// 有的存档写到一半坏了一处：前面的照样给，说明一声。
func TestJSONKeepsWhatItReadBeforeAnError(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"title":"the long journey home","money":1010261,"days":70,`)
	b.WriteString(`"hero":{"name":"Alice","hp":30},"bag":[1,2,3],"done":true,"level":12,"golds":5,`)
	b.WriteString(`"broken":"string""oops","after":1}`) // 游戏自己写坏的：两个字符串贴在一起
	root, note, ok := parseJSON([]byte(b.String()))
	if !ok || note == "" {
		t.Fatalf("ok=%v note=%q, want the readable part with a note", ok, note)
	}
	// 坏掉的那一项自己读得完（值是 "string"），错在它后面。
	if got := names(root.Children); got != "title, money, days, hero, bag, done, level, golds, broken" {
		t.Errorf("fields = %q, want everything up to the broken spot", got)
	}
}

// 开头碰巧像 JSON 的别的东西不算：读到得太少。
func TestJSONDoesNotPassALikelyStartOffAsJSON(t *testing.T) {
	if _, _, ok := parseJSON([]byte(`{"a":1,"b":2,"c":3" and then prose goes on and on`)); ok {
		t.Error("too short to count")
	}
	if _, _, ok := parseJSON([]byte(`{"money": 5, "days": 3, "hp": 30, "note": "a very long note indeed"} trailing prose here`)); ok {
		t.Error("a complete object followed by other text is not JSON")
	}
}

func TestJSONAcceptsBOMAndTopLevelArray(t *testing.T) {
	root, _, ok := parseJSON(append([]byte{0xEF, 0xBB, 0xBF}, []byte("[1,2,3]")...))
	if !ok || root.Kind != List || root.Count != 3 {
		t.Errorf("BOM + array: ok=%v kind=%s count=%d", ok, root.Kind, root.Count)
	}
}
