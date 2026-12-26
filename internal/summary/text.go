package summary

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

var (
	utf16LEBOM  = []byte{0xFF, 0xFE}
	utf16BEBOM  = []byte{0xFE, 0xFF}
	sectionLine = regexp.MustCompile(`^\s*\[\s*(.*?)\s*\]\s*$`)
	// 键值行的键：不能以空白或分隔符开头，里面也不能有 JSON 和标记语言里的符号——
	// 免得把一行 JSON（"appid":"…"）或网页标签（<div class="x">）当成键值。
	keyValueLine = regexp.MustCompile(`^([^\s=:#;\[\]<][^=:{}"'|<>\\]*?)\s*[=:]\s*(.*)$`)
)

// parseTextFile 把能当文字读的 data 读成摘要：大多是 [小节] 加 键=值 的配置式存档，其余按纯文本给前几行。
func parseTextFile(data []byte) (Node, string, bool) {
	s, ok := decodeText(data)
	if !ok || !looksText(s) {
		return Node{}, "", false
	}
	lines := strings.Split(s, "\n")
	var kv, sections, others int
	keys := map[string]int{} // 每个键出现了几次
	for _, line := range lines {
		t := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if t == "" || isComment(t) {
			continue
		}
		switch {
		case sectionLine.MatchString(t):
			sections++
		case keyValueLine.MatchString(t):
			keys[keyValueLine.FindStringSubmatch(t)[1]]++
			kv++
		default:
			others++
		}
	}
	// 几乎每行都是 [小节] 或 键=值，键又不怎么重复，才是配置式存档。日志也满篇是「名字: 内容」，
	// 但夹着大段别的话，名字还翻来覆去就那几个（LogInit:、LogPakFile:……），所以按纯文本给。
	if kv >= 1 && (sections >= 1 || kv >= 2) && others*4 <= kv+sections+others && repeatedKeys(keys)*4 <= kv {
		return parseINI(lines), FormatINI, true
	}
	// 整篇像编码过的数据：文字是能当文字读，但不是给人读的，按认不出处理，别铺一墙乱码。
	if looksEncoded(s) {
		return Node{}, "", false
	}
	return textNode(lines), FormatText, true
}

// repeatedKeys 数一数有多少行的键是前面出现过的。
func repeatedKeys(keys map[string]int) int {
	n := 0
	for _, c := range keys {
		n += c - 1
	}
	return n
}

func isComment(t string) bool {
	return strings.HasPrefix(t, ";") || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "//")
}

// parseINI 把 [小节] 和 键=值 读成树：小节是对象，键值是字段。值看着像数字或真假就按标量给。
func parseINI(lines []string) Node {
	root := Node{Kind: Object}
	// 当前往哪个对象里放：-1 是根，其余是 root.Children 的下标。不用指针——往切片里追加后旧指针会失效。
	at := -1
	var overflow Node // 列满了之后的小节，内容照样读，只是不进树
	addSection := func(name string) {
		if len(root.Children) < MaxChildren {
			root.Children = append(root.Children, Node{Name: name, Kind: Object})
			at = len(root.Children) - 1
		} else {
			at = -2
		}
		root.Count++
	}
	add := func(n Node) {
		var to *Node
		switch at {
		case -1:
			to = &root
		case -2:
			to = &overflow
		default:
			to = &root.Children[at]
		}
		if len(to.Children) < MaxChildren {
			to.Children = append(to.Children, n)
		}
		to.Count++
	}
	for _, line := range lines {
		t := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if t == "" || isComment(t) {
			continue
		}
		if m := sectionLine.FindStringSubmatch(t); m != nil {
			addSection(m[1])
			continue
		}
		if m := keyValueLine.FindStringSubmatch(t); m != nil {
			add(valueNode(m[1], m[2]))
			continue
		}
		add(Node{Kind: Text, Value: clip(t)})
	}
	fixParents(&root)
	return root
}

// fixParents 让每个对象算出自己没列出来的字段数。
func fixParents(n *Node) {
	for i := range n.Children {
		fixParents(&n.Children[i])
	}
	if n.Kind == Object || n.Kind == List {
		n.More = n.Count - len(n.Children)
		if n.Kind == Object {
			finishPreview(n)
		}
	}
}

// valueNode 把一行里等号右边的话变成字段：整数、小数、真假按标量，其余按文本。
func valueNode(name, raw string) Node {
	name = strings.TrimSpace(name)
	raw = strings.TrimSpace(raw)
	raw = strings.Trim(raw, `"`)
	if _, err := strconv.ParseInt(raw, 0, 64); err == nil {
		return Node{Name: name, Kind: Scalar, Value: raw}
	}
	if _, err := strconv.ParseFloat(raw, 64); err == nil {
		return Node{Name: name, Kind: Scalar, Value: raw}
	}
	switch strings.ToLower(raw) {
	case "true", "false":
		return Node{Name: name, Kind: Scalar, Value: strings.ToLower(raw)}
	}
	return Node{Name: name, Kind: Text, Value: clip(raw)}
}

// textNode 是纯文本的摘要：只给开头 MaxLines 行。
func textNode(lines []string) Node {
	// 结尾的空行不算内容。
	end := len(lines)
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	shown := min(end, MaxLines)
	var b strings.Builder
	for _, line := range lines[:shown] {
		b.WriteString(strings.TrimSuffix(line, "\r"))
		b.WriteByte('\n')
	}
	text := []rune(b.String())
	if len(text) > MaxTextChars {
		shown-- // 被截断的那一行不完整，不算显示过
		text = text[:MaxTextChars]
	}
	return Node{Kind: Text, Value: string(text), Count: end, More: end - shown}
}

// decodeText 认文字编码：带 BOM 的按 BOM；看着像不带 BOM 的 UTF-16 的也认；其余要是合法的 UTF-8。
// 别的编码（Shift-JIS、GBK 这些）这里不认，当二进制处理。
func decodeText(data []byte) (string, bool) {
	switch {
	case bytes.HasPrefix(data, utf8BOM):
		data = data[3:]
	case bytes.HasPrefix(data, utf16LEBOM):
		return decodeUTF16(data[2:], true), true
	case bytes.HasPrefix(data, utf16BEBOM):
		return decodeUTF16(data[2:], false), true
	case looksUTF16LE(data):
		return decodeUTF16(data, true), true
	}
	if !utf8.Valid(data) {
		return "", false
	}
	return string(data), true
}

// looksUTF16LE 粗判是不是不带 BOM 的 UTF-16：以英文为主的文本，奇数字节大半是 0，偶数字节大半不是。
func looksUTF16LE(data []byte) bool {
	n := min(len(data)/2, 4096)
	if n < 8 || len(data)%2 != 0 {
		return false
	}
	oddZero, evenPrint := 0, 0
	for i := 0; i < n; i++ {
		if data[2*i+1] == 0 {
			oddZero++
		}
		if c := data[2*i]; c >= 0x20 && c < 0x7F {
			evenPrint++
		}
	}
	return oddZero*4 >= n && evenPrint*4 >= n
}

func decodeUTF16(data []byte, le bool) string {
	u := make([]uint16, len(data)/2)
	for i := range u {
		if le {
			u[i] = uint16(data[2*i]) | uint16(data[2*i+1])<<8
		} else {
			u[i] = uint16(data[2*i])<<8 | uint16(data[2*i+1])
		}
	}
	return string(utf16.Decode(u))
}

// looksText 判断一段文字是不是给人看的：没有 NUL，开头一段里几乎全是可打印的字符。
func looksText(s string) bool {
	if strings.ContainsRune(s, 0) {
		return false
	}
	total, printable, solid := 0, 0, 0
	for i, r := range s {
		if i >= 64<<10 {
			break
		}
		total++
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			printable++ // 换行和制表当然算正常文字
		case unicode.IsPrint(r):
			printable++
			if !unicode.IsSpace(r) {
				solid++
			}
		}
	}
	return total > 0 && solid > 0 && printable*20 >= total*19
}

// looksEncoded 判断一段能当文字读的内容，是不是其实整篇都像编码过的数据：大部分非空白字符都在
// 很长的、只由 ASCII 字母数字和 + / = _ - 组成的串里（整段 base64、hex 之类）。这类文字没有
// 给人读的空格和标点，铺在界面上只是一堵墙，按认不出格式处理，想看再去点「看原始文字」。
// 正常文字里偶尔夹一两个长串（网址、令牌）不受影响；中文没有空格但不算编码字符，也不会中招。
func looksEncoded(s string) bool {
	const (
		sampleRunes = 8192 // 只看开头一段，够判断了
		longToken   = 32   // 这么长的连续串才算可疑
		minSolid    = 256  // 太短的不判，免得把一两个长串当成整篇
	)
	rs := []rune(s)
	if len(rs) > sampleRunes {
		rs = rs[:sampleRunes]
	}
	solid, inLong := 0, 0
	run, ok := 0, true
	flush := func() {
		if ok && run >= longToken {
			inLong += run
		}
		run, ok = 0, true
	}
	for _, r := range rs {
		if unicode.IsSpace(r) {
			flush()
			continue
		}
		solid++
		if r < 128 && encodedChar(r) {
			run++
		} else {
			flush()
		}
	}
	flush()
	return solid >= minSolid && inLong*10 >= solid*6
}

// encodedChar 是 base64（含 URL 安全变体和填充）和 hex 会用到的字符。
func encodedChar(r rune) bool {
	switch {
	case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		return true
	}
	switch r {
	case '+', '/', '=', '_', '-':
		return true
	}
	return false
}
