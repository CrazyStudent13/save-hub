package summary

import (
	"strings"
	"testing"
)

func TestParseDispatchesByFormat(t *testing.T) {
	w := newWriter()
	w.b = sampleSave(w, nil, func() {})
	w.end()

	cases := []struct {
		name   string
		data   []byte
		format string
	}{
		{"json", []byte(`{"a":1}`), FormatJSON},
		{"dotnet", w.b, FormatNRBF},
		{"ini", []byte("[a]\nb=1\n"), FormatINI},
		{"text", []byte("你好\n"), FormatText},
		{"binary", []byte{0x4d, 0x5a, 0x90, 0x00, 0x03, 0x00}, ""},
	}
	for _, c := range cases {
		res := Parse(c.data, false)
		if res.Format != c.format {
			t.Errorf("%s: format = %q, want %q", c.name, res.Format, c.format)
		}
		if (res.Root == nil) != (c.format == "") {
			t.Errorf("%s: root present = %v, want %v", c.name, res.Root != nil, c.format == "")
		}
	}
}

func TestParseUnknownAndEmpty(t *testing.T) {
	if res := Parse(nil, false); res.Root != nil || res.Note == "" {
		t.Errorf("empty file: root=%v note=%q", res.Root, res.Note)
	}
	res := Parse([]byte("\r\n  \t\r\n"), false)
	if res.Root != nil || res.Note == "" {
		t.Errorf("whitespace only: root=%v note=%q", res.Root, res.Note)
	}
	res = Parse([]byte{1, 2, 3, 4}, true)
	if res.Root != nil || !strings.Contains(res.Note, "开头") {
		t.Errorf("truncated unknown: root=%v note=%q", res.Root, res.Note)
	}
}

// JSON 解析不完整的文本（比如被截断）别落到别的格式里乱猜。
func TestParseTruncatedJSONIsNotTakenForSomethingElse(t *testing.T) {
	res := Parse([]byte(`{"money": 12`), true)
	if res.Format == FormatJSON || res.Root == nil {
		t.Errorf("truncated JSON: format=%q, want it to fall back to text", res.Format)
	}
}

func TestClip(t *testing.T) {
	if got := clip("  a\t\nb  "); got != "a b" {
		t.Errorf("whitespace is collapsed: %q", got)
	}
	if got := clip(strings.Repeat("字", MaxString+3)); got != strings.Repeat("字", MaxString)+"…" {
		t.Errorf("long strings are cut with an ellipsis: %d runes", len([]rune(got)))
	}
}
