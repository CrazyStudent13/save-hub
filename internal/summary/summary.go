// Package summary 把存档文件读成「字段 → 值」的摘要，给人在挑备份的时候看。只读。
//
// 认格式只看文件本身的样子，不看是哪款游戏：认得出的按格式解析成树，认不出的老实说认不出。
// 现在支持 JSON、INI（键值文本）、纯文本、.NET 的二进制序列化（Unity 游戏常用 BinaryFormatter 存档）、
// 虚幻引擎的 GVAS 存档、柚子社 / KiriKiri 的 KSD（压缩的 TJS，常附在 BMP/PNG 缩略图后面），
// 以及 RPG Maker MV/MZ 的 .rpgsave / .rmmzsave（LZString 或 zlib 压缩的 JSON）。
package summary

import (
	"bytes"
	"strings"
)

// 认得的格式。
const (
	FormatJSON     = "json"     // JSON
	FormatINI      = "ini"      // [小节] 加 键=值
	FormatText     = "text"     // 其余能当文字读的
	FormatNRBF     = "dotnet"   // .NET BinaryFormatter 的二进制序列化
	FormatRPGMaker = "rpgmaker" // RPG Maker MV/MZ 存档（解开 LZString / zlib 后的 JSON）
)

// 节点的类型。
const (
	Scalar = "scalar" // 数字、真假、null
	Text   = "text"   // 字符串
	List   = "list"   // 列表
	Object = "object" // 有名字段的一组
)

// Node 是摘要树上的一个节点：一个字段、一个列表项，或者整个文件。
type Node struct {
	Name     string `json:"name"`               // 字段名；根和列表项没有名字
	Kind     string `json:"kind"`               // scalar、text、list、object
	Value    string `json:"value,omitempty"`    // scalar、text：给人看的值
	Children []Node `json:"children,omitempty"` // list、object：列出来的子项
	Count    int    `json:"count,omitempty"`    // list、object：子项总数，包括没列出来的
	More     int    `json:"more,omitempty"`     // 没列出来的子项数
	Preview  string `json:"preview,omitempty"`  // list、object：前几项拼成的一句话
}

// Result 是一个文件的摘要。
type Result struct {
	Format string  // FormatXXX；认不出时为空
	Root   *Node   // 摘要树的根；认不出格式时为空
	Note   string  // 要说明的事，比如解析到一半认不出了；没有就空
	Brief  []Brief // 概况里挑出来的顶层字段；纯文本、根是列表或认不出时为空
	Hidden int     // 没放进概况的顶层字段数
}

// 摘要的上限。存档有大有小，这里只保证看得过来，不保证列全。
const (
	MaxDepth     = 8     // 再深的容器只显示一行
	MaxChildren  = 60    // 一个容器最多列出多少个子项
	MaxString    = 80    // 一个字符串最多显示多少个字
	PreviewItems = 6     // 列表、对象的一句话预览里放几项
	MaxLines     = 200   // 纯文本最多显示多少行
	MaxTextChars = 4000  // 纯文本最多显示多少个字
	MaxNodes     = 20000 // 整棵树最多生成多少个节点
)

// Parse 认出 data 的格式并读成摘要。truncated 为 true 说明 data 只是文件的开头。
func Parse(data []byte, truncated bool) Result {
	if len(data) == 0 {
		return Result{Note: "空文件"}
	}
	if root, note, ok := parseJSON(data); ok {
		return parsedJSON(&root, note, truncated, data)
	}
	if res, ok := parseKSD(data); ok {
		return finishKSD(res, truncated)
	}
	if res, ok := parseRPGMaker(data); ok {
		return res
	}
	if res, ok := parseNRBF(data); ok {
		return parsed(res.Format, res.Root, res.Note, truncated)
	}
	if root, format, ok := parseTextFile(data); ok {
		return parsed(format, &root, "", truncated)
	}
	if res, ok := parseGVAS(data); ok {
		return parsed(res.Format, res.Root, res.Note, truncated)
	}
	if res, ok := parsePacked(data); ok {
		return parsed(res.Format, res.Root, res.Note, truncated)
	}
	if truncated {
		return Result{Note: "文件比较大，只读了开头，认不出格式"}
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return Result{Note: "文件里只有空白"}
	}
	return Result{Note: "认不出这个文件的格式"}
}

// parsed 拼出结果。只读了文件开头时，没读完是意料之中的，说明换成这个原因。
func parsed(format string, root *Node, note string, truncated bool) Result {
	if truncated && note != "" {
		note = "文件比较大，只读了开头，摘要可能不完整"
	}
	res := Result{Format: format, Root: root, Note: note}
	if root != nil {
		switch root.Kind {
		case Object:
			fields := rootFields(root)
			if len(fields) > 0 {
				res.Brief, res.Hidden = pickBrief(fields, root.Count)
			} else {
				res.Hidden = root.Count
			}
		case List:
			// 没有字段名可挑，剩下多少项如实给出。
			res.Hidden = root.Count
		}
	}
	return res
}

// parsedJSON 拼出 JSON 的摘要。概况另外扫一遍全部顶层字段：展示树里列不下的字段也可能有进度。
func parsedJSON(root *Node, note string, truncated bool, data []byte) Result {
	res := parsed(FormatJSON, root, note, truncated)
	if root == nil || root.Kind != Object {
		return res
	}
	if fields := jsonFields(data); len(fields) > 0 {
		total := root.Count
		if len(fields) > total {
			total = len(fields)
		}
		res.Brief, res.Hidden = pickBrief(fields, total)
	}
	return res
}

// clip 把字符串压成一行并截到 MaxString 个字，长了在后面加省略号。
func clip(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if rs := []rune(s); len(rs) > MaxString {
		return string(rs[:MaxString]) + "…"
	}
	return s
}

// finishPreview 给列表和对象补上一句话预览，收起的时候也看得出里面是什么：
// 列表列前几项的值；对象列前几个「字段 值」，值还是列表或对象的只列字段名。
func finishPreview(n *Node) {
	var parts []string
	for _, c := range n.Children {
		if len(parts) >= PreviewItems {
			break
		}
		switch {
		case c.Kind == Scalar || c.Kind == Text:
			if n.Kind == Object && c.Name != "" {
				parts = append(parts, c.Name+" "+brief(c.Value))
			} else {
				parts = append(parts, c.Value)
			}
		case n.Kind == Object && c.Name != "":
			parts = append(parts, c.Name)
		default:
			parts = append(parts, kindLabel(c.Kind))
		}
	}
	n.Preview = strings.Join(parts, ", ")
	if n.More > 0 || len(parts) < len(n.Children) {
		n.Preview += " …" // 还有没列出来的，或者列出来了但没放进这句
	}
}

// brief 把预览里的值再截短些，一个字段别占掉整句。
func brief(s string) string {
	const max = 30
	if s == "" {
		return `""`
	}
	if rs := []rune(s); len(rs) > max {
		return string(rs[:max]) + "…"
	}
	return s
}

func kindLabel(kind string) string {
	switch kind {
	case List:
		return "列表"
	case Object:
		return "对象"
	}
	return kind
}
