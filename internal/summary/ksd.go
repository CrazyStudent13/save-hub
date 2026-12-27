package summary

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// FormatKSD 是柚子社 / KiriKiri 引擎的 KSD 存档：zlib 压缩的 UTF-16LE TJS 字面量。
// 不少游戏把每格存档直接接在 BMP/PNG 缩略图后面（魔数 FE FE 02 FF），这里两种都认。
//
// 文件自身只认格式不看扩展名：开头的魔数、图片头之后跟着的魔数都算数。
const FormatKSD = "ksd"

// ksdMagic 是 KSD 数据块的开头。魔数之后是 1 字节标记 + 8 字节压缩长度 + 8 字节解压长度，
// 再往后是 zlib 流；有些写法没有那些长度，所以这里只在开头 64 字节里找 zlib 头。
var ksdMagic = []byte{0xFE, 0xFE, 0x02, 0xFF}

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// ksdStart 找 KSD 数据从哪里开始：文件本身就是 KSD，或者是 BMP/PNG 图片后面附着的 KSD。
// 找不到、图片头不完整、像素数据越界时返回 -1。
func ksdStart(data []byte) int {
	if len(data) >= len(ksdMagic) && bytes.Equal(data[:len(ksdMagic)], ksdMagic) {
		return 0
	}
	if len(data) >= 2 && data[0] == 'B' && data[1] == 'M' {
		if end, ok := bmpDataEnd(data); ok {
			return ksdAt(data, end)
		}
		return -1
	}
	if len(data) >= len(pngSignature) && bytes.HasPrefix(data, pngSignature) {
		if end, ok := pngDataEnd(data); ok {
			return ksdAt(data, end)
		}
	}
	return -1
}

// ksdAt 从图片数据的结尾找 KSD 魔数；中间允许夹几个对齐用的 0 字节。
func ksdAt(data []byte, end int) int {
	if end < 0 || end > len(data) {
		return -1
	}
	i := end
	for i < len(data) && i < end+64 && data[i] == 0 {
		i++
	}
	if i+len(ksdMagic) <= len(data) && bytes.Equal(data[i:i+len(ksdMagic)], ksdMagic) {
		return i
	}
	return -1
}

// bmpDataEnd 按 BMP 头算出像素数据的结尾。只处理未压缩的 24/32 位（以及同样按行对齐的
// 其他未压缩位深）；压缩过、头不完整或像素数据超出 data 的都返回 false。
func bmpDataEnd(data []byte) (int, bool) {
	if len(data) < 54 || data[0] != 'B' || data[1] != 'M' {
		return 0, false
	}
	off := int64(binary.LittleEndian.Uint32(data[10:14]))
	dib := binary.LittleEndian.Uint32(data[14:18])
	var w, h int64
	var bpp uint16
	var comp uint32
	if dib == 12 { // BITMAPCOREHEADER：OS/2 的小头，宽高是 uint16，没有压缩字段
		w = int64(binary.LittleEndian.Uint16(data[18:20]))
		h = int64(binary.LittleEndian.Uint16(data[20:22]))
		bpp = binary.LittleEndian.Uint16(data[24:26])
	} else {
		w = int64(int32(binary.LittleEndian.Uint32(data[18:22])))
		h = int64(int32(binary.LittleEndian.Uint32(data[22:26])))
		bpp = binary.LittleEndian.Uint16(data[28:30])
		comp = binary.LittleEndian.Uint32(data[30:34])
	}
	if w <= 0 || h == 0 || bpp == 0 || bpp > 32 {
		return 0, false
	}
	// BI_RGB 是未压缩；BI_BITFIELDS 的 16/32 位像素同样是按行对齐的定长行，结尾也能算。
	if comp != 0 && !(comp == 3 && (bpp == 16 || bpp == 32)) {
		return 0, false
	}
	if h < 0 {
		h = -h
	}
	// 头里的宽高不可信时别参与乘法，免得溢出。
	if w > 1<<20 || h > 1<<20 {
		return 0, false
	}
	stride := ((w*int64(bpp) + 31) / 32) * 4
	end := off + stride*h
	if off < 14 || end < off || end > int64(len(data)) {
		return 0, false
	}
	return int(end), true
}

// pngDataEnd 顺着 PNG 的块走到 IEND，返回 IEND（含 CRC）之后的偏移。
func pngDataEnd(data []byte) (int, bool) {
	if len(data) < len(pngSignature) || !bytes.HasPrefix(data, pngSignature) {
		return 0, false
	}
	pos := len(pngSignature)
	for {
		if pos+8 > len(data) {
			return 0, false
		}
		n := int64(binary.BigEndian.Uint32(data[pos : pos+4]))
		typ := data[pos+4 : pos+8]
		if n > 1<<30 {
			return 0, false
		}
		pos += 8
		if int64(pos)+n+4 > int64(len(data)) {
			return 0, false
		}
		pos += int(n) + 4 // 数据 + CRC
		if bytes.Equal(typ, []byte("IEND")) {
			return pos, true
		}
	}
}

// isZlibHeader 粗判是不是 zlib 流的开头（RFC 1950）：压缩方法 8、窗口不超过 32K、没有预置字典。
func isZlibHeader(b []byte) bool {
	if len(b) < 2 {
		return false
	}
	cmf, flg := b[0], b[1]
	if cmf&0x0f != 8 || cmf>>4 > 7 || flg&0x20 != 0 {
		return false
	}
	return (int(cmf)<<8|int(flg))%31 == 0
}

// decodeKSDText 把解压出来的内容当成 TJS 文本：带 BOM 按 BOM；不带 BOM 时多数是 UTF-16LE，
// 少数直接是 UTF-8。真正的识别交给后面的 TJS 解析器，这里只负责解码。
func decodeKSDText(raw []byte) string {
	switch {
	case bytes.HasPrefix(raw, utf16LEBOM):
		return decodeUTF16(raw[2:], true)
	case bytes.HasPrefix(raw, utf16BEBOM):
		return decodeUTF16(raw[2:], false)
	case bytes.HasPrefix(raw, utf8BOM):
		return string(raw[3:])
	}
	if looksKSDUTF16LE(raw) {
		return decodeUTF16(raw, true)
	}
	if utf8.Valid(raw) {
		return string(raw)
	}
	return decodeUTF16(raw, true)
}

// looksKSDUTF16LE 看开头一小段的高字节是不是大多是 0：TJS 的字面量以 ASCII 语法为主，
// 不带 BOM 的 UTF-16LE 能这样认出来；普通的 UTF-8 TJS 文本不会。
func looksKSDUTF16LE(raw []byte) bool {
	n := len(raw) / 2
	if n == 0 {
		return false
	}
	if n > 128 {
		n = 128
	}
	zeros := 0
	for i := 0; i < n; i++ {
		if raw[2*i+1] == 0 {
			zeros++
		}
	}
	return zeros*3 >= n
}

// parseKSD 认 KSD（独立文件或图片后面附着的），解开压缩并解析 TJS，整理成适合看和给 AI 的树。
func parseKSD(data []byte) (Result, bool) {
	start := ksdStart(data)
	if start < 0 {
		return Result{}, false
	}
	seg := data[start:]
	limit := len(seg) - 1
	if limit > 64 {
		limit = 64
	}
	for i := 0; i < limit; i++ {
		if !isZlibHeader(seg[i:]) {
			continue
		}
		zr, err := zlib.NewReader(bytes.NewReader(seg[i:]))
		if err != nil {
			continue
		}
		out, rerr := io.ReadAll(io.LimitReader(zr, maxUnpacked+1))
		zr.Close()
		if len(out) == 0 || len(out) > maxUnpacked {
			continue
		}
		text := decodeKSDText(out)
		if !tjsStartOK(text) {
			continue
		}
		raw, pnote, trimmed := parseTJS(text)
		if raw == nil {
			continue
		}
		if rerr != nil && pnote == "" {
			pnote = "KSD 数据不完整，摘要可能不完整"
		}
		root, save := organizeKSD(raw)
		return ksdResult(root, save, trimmed, pnote), true
	}
	return Result{}, false
}

// ksdResult 拼出 KSD 的结果：说明里有解压和裁剪的情况；概况对存档树手工挑，
// 其它 KSD（全局解锁、设置之类）沿用通用的按字段名挑法。
func ksdResult(root *Node, save, trimmed bool, pnote string) Result {
	note := "已解开 KSD 压缩"
	if trimmed {
		note += "；对话历史、消息层等大块内容未列出"
	}
	if pnote != "" {
		note += "；" + pnote
	}
	res := Result{Format: FormatKSD, Root: root, Note: note}
	if root == nil {
		return res
	}
	switch root.Kind {
	case Object:
		if save {
			res.Brief, res.Hidden = ksdSaveBrief(root)
			return res
		}
		if fields := rootFields(root); len(fields) > 0 {
			res.Brief, res.Hidden = pickBrief(fields, root.Count)
		} else {
			res.Hidden = root.Count
		}
	case List:
		res.Hidden = root.Count
	}
	return res
}

// finishKSD 给只读了开头的截断文件换上一致的说明。
func finishKSD(res Result, truncated bool) Result {
	if truncated && res.Note != "" {
		res.Note = "文件比较大，只读了开头，摘要可能不完整"
	}
	return res
}

// ---------- TJS 字面量解析 ----------

type ksdTrim int

const (
	ksdKeep ksdTrim = iota
	ksdDrop
	ksdCount
	ksdHistoryData
)

// tjsParser 只解析数据：TJS 的字典、数组、字符串和数字，不执行任何表达式。
// 预算和深度上限跟其它格式一样，超过上限只跳过、不建节点。
type tjsParser struct {
	src     string
	pos     int
	budget  int
	note    string
	trimmed bool
}

// tjsStartOK 粗看解出来的文字像不像 TJS 字面量的开头，免得把碰巧是 zlib 头的东西当 KSD。
func tjsStartOK(text string) bool {
	p := &tjsParser{src: text}
	p.skipSpace()
	p.skipConst()
	p.skipSpace()
	if p.pos >= len(p.src) {
		return false
	}
	c := p.src[p.pos]
	return c == '[' || c == '"' || c == '\'' || c == '-' || c == '+' || c == '.' ||
		(c >= '0' && c <= '9') || (c == '%' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '[')
}

// parseTJS 读一个 TJS 字面量，返回树、说明和是否裁过字段。语法读不动时把已经读到的部分留下。
func parseTJS(text string) (*Node, string, bool) {
	p := &tjsParser{src: text, budget: MaxNodes}
	root, _ := p.parseValue(0, "")
	if root.Kind == "" {
		return nil, p.note, p.trimmed
	}
	p.skipSpace()
	if p.pos < len(p.src) && p.src[p.pos] == ';' {
		p.pos++
		p.skipSpace()
	}
	if p.pos < len(p.src) {
		p.fail("TJS 后面有多余内容，摘要可能不完整")
	}
	return &root, p.note, p.trimmed
}

func (p *tjsParser) fail(msg string) {
	if p.note == "" {
		p.note = msg
	}
}

func (p *tjsParser) eof() bool { return p.pos >= len(p.src) }

// skipSpace 跳过空白、// 行注释和 /* */ 块注释。
func (p *tjsParser) skipSpace() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r', '\v', '\f', 0:
			p.pos++
		case '/':
			if p.pos+1 >= len(p.src) {
				return
			}
			switch p.src[p.pos+1] {
			case '/':
				p.pos += 2
				for p.pos < len(p.src) && p.src[p.pos] != '\n' {
					p.pos++
				}
			case '*':
				end := strings.Index(p.src[p.pos+2:], "*/")
				if end < 0 {
					p.pos = len(p.src)
					p.fail("TJS 注释没有结束，摘要可能不完整")
					return
				}
				p.pos += 2 + end + 2
			default:
				return
			}
		default:
			return
		}
	}
}

// skipConst 跳过可选的 (const) / (var) 前缀。
func (p *tjsParser) skipConst() {
	for {
		save := p.pos
		if p.eof() || p.src[p.pos] != '(' {
			return
		}
		p.pos++
		p.skipSpace()
		start := p.pos
		for p.pos < len(p.src) && isTJSIdent(p.src[p.pos]) {
			p.pos++
		}
		word := p.src[start:p.pos]
		p.skipSpace()
		if (word == "const" || word == "var") && p.pos < len(p.src) && p.src[p.pos] == ')' {
			p.pos++
			continue
		}
		p.pos = save
		return
	}
}

func isTJSIdent(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func isTJSIdentStart(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isTJSNumberChar(c byte) bool {
	switch {
	case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		return true
	}
	switch c {
	case 'x', 'X', 'p', 'P', '+', '-', '.':
		return true
	}
	return false
}

// childTrim 决定 KSD 存档里哪些大块内容不展开：顶层 history、core 里只留条数或直接裁掉的
// 引擎/对话字段、scenePlayer 的历史列表。其它 KSD（设置、解锁表）没有这些路径，不受影响。
func childTrim(parentPath, key string) ksdTrim {
	switch parentPath {
	case "":
		if key == "history" {
			return ksdCount
		}
	case "core":
		switch key {
		case "renderMsg", "foreMessageLayers", "backMessageLayers", "se", "bgm", "autoface", "mainConductor", "movies":
			return ksdDrop
		case "historyData":
			return ksdHistoryData
		}
	case "core.scenePlayer":
		switch key {
		case "histories", "historyOfStore":
			return ksdCount
		}
	}
	return ksdKeep
}

func joinPath(parent, key string) string {
	if parent == "" {
		return key
	}
	return parent + "." + key
}

// parseValue 读一个值。depth 是它在展示树里的深度；超过 MaxDepth 的容器只留一行占位并跳过。
func (p *tjsParser) parseValue(depth int, path string) (Node, bool) {
	p.skipSpace()
	p.skipConst()
	p.skipSpace()
	if p.eof() {
		p.fail("TJS 内容不完整，摘要可能不完整")
		return Node{}, false
	}
	if p.budget <= 0 {
		if !p.skipValue(depth) {
			return Node{}, false
		}
		return Node{}, true
	}
	p.budget--
	c := p.src[p.pos]
	switch {
	case c == '%' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '[':
		if depth >= MaxDepth {
			n := Node{Kind: Object, Value: "…"}
			if !p.skipValue(depth + 1) {
				return n, false
			}
			return n, true
		}
		return p.parseObject(depth, path)
	case c == '[':
		if depth >= MaxDepth {
			n := Node{Kind: List, Value: "…"}
			if !p.skipValue(depth + 1) {
				return n, false
			}
			return n, true
		}
		return p.parseArray(depth)
	case c == '"' || c == '\'':
		s, ok := p.parseString()
		if !ok {
			return Node{}, false
		}
		return Node{Kind: Text, Value: clip(s)}, true
	case c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9'):
		lit, ok := p.parseNumber()
		if !ok {
			return Node{}, false
		}
		return Node{Kind: Scalar, Value: lit}, true
	default:
		word, ok := p.parseWord()
		if !ok {
			p.fail("TJS 里有认不出的内容，摘要可能不完整")
			return Node{}, false
		}
		switch word {
		case "true", "false", "void", "null", "NaN", "Infinity":
			return Node{Kind: Scalar, Value: word}, true
		default:
			p.fail("TJS 里有认不出的内容，摘要可能不完整")
			return Node{}, false
		}
	}
}

// parseObject 读 (const) %[ "键" => 值, ... ]，开头的 %[ 还没读。
func (p *tjsParser) parseObject(depth int, path string) (Node, bool) {
	p.pos += 2 // %[
	n := Node{Kind: Object}
	for {
		p.skipSpace()
		if p.eof() {
			p.fail("TJS 内容不完整，摘要可能不完整")
			p.finish(&n)
			return n, false
		}
		if p.src[p.pos] == ']' {
			p.pos++
			p.finish(&n)
			return n, true
		}
		key, ok := p.parseKey()
		if !ok {
			p.finish(&n)
			return n, false
		}
		p.skipSpace()
		if !p.consumeSep() {
			p.fail("TJS 字典里缺少 =>，摘要可能不完整")
			p.finish(&n)
			return n, false
		}
		trim := childTrim(path, key)
		if trim == ksdDrop {
			p.trimmed = true
			if !p.skipValue(depth + 1) {
				p.finish(&n)
				return n, false
			}
		} else if trim == ksdCount || trim == ksdHistoryData {
			p.trimmed = true
			if len(n.Children) < MaxChildren && p.budget > 0 {
				child, ok := p.parseCounted(key, trim, depth+1)
				if child.Kind != "" {
					n.Children = append(n.Children, child)
					n.Count++
				}
				if !ok {
					p.finish(&n)
					return n, false
				}
			} else {
				if !p.skipValue(depth + 1) {
					p.finish(&n)
					return n, false
				}
				n.Count++
			}
		} else if len(n.Children) < MaxChildren && p.budget > 0 {
			child, ok := p.parseValue(depth+1, joinPath(path, key))
			if child.Kind != "" {
				child.Name = key
				n.Children = append(n.Children, child)
				n.Count++
			}
			if !ok {
				p.finish(&n)
				return n, false
			}
		} else {
			if !p.skipValue(depth + 1) {
				p.finish(&n)
				return n, false
			}
			n.Count++
		}
		p.skipSpace()
		if p.eof() {
			p.fail("TJS 内容不完整，摘要可能不完整")
			p.finish(&n)
			return n, false
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
		case ']':
			p.pos++
			p.finish(&n)
			return n, true
		default:
			p.fail("TJS 字典里有多余的内容，摘要可能不完整")
			p.finish(&n)
			return n, false
		}
	}
}

// parseArray 读 (const) [ 值, ... ]，开头的 [ 还没读。
func (p *tjsParser) parseArray(depth int) (Node, bool) {
	p.pos++ // [
	n := Node{Kind: List}
	for {
		p.skipSpace()
		if p.eof() {
			p.fail("TJS 内容不完整，摘要可能不完整")
			p.finish(&n)
			return n, false
		}
		if p.src[p.pos] == ']' {
			p.pos++
			p.finish(&n)
			return n, true
		}
		if len(n.Children) < MaxChildren && p.budget > 0 {
			child, ok := p.parseValue(depth+1, "")
			if child.Kind != "" {
				n.Children = append(n.Children, child)
				n.Count++
			}
			if !ok {
				p.finish(&n)
				return n, false
			}
		} else {
			if !p.skipValue(depth + 1) {
				p.finish(&n)
				return n, false
			}
			n.Count++
		}
		p.skipSpace()
		if p.eof() {
			p.fail("TJS 内容不完整，摘要可能不完整")
			p.finish(&n)
			return n, false
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
		case ']':
			p.pos++
			p.finish(&n)
			return n, true
		default:
			p.fail("TJS 列表里有多余的内容，摘要可能不完整")
			p.finish(&n)
			return n, false
		}
	}
}

// parseKey 读字典的键：带引号的字符串，或者不带引号的标识符。
func (p *tjsParser) parseKey() (string, bool) {
	p.skipSpace()
	if p.eof() {
		p.fail("TJS 内容不完整，摘要可能不完整")
		return "", false
	}
	if c := p.src[p.pos]; c == '"' || c == '\'' {
		return p.parseString()
	}
	if !isTJSIdentStart(p.src[p.pos]) {
		p.fail("TJS 字典的键认不出，摘要可能不完整")
		return "", false
	}
	start := p.pos
	for p.pos < len(p.src) && isTJSIdent(p.src[p.pos]) {
		p.pos++
	}
	return p.src[start:p.pos], true
}

// consumeSep 吃字典的键值分隔符：TJS 写 =>，也兼容冒号。
func (p *tjsParser) consumeSep() bool {
	if strings.HasPrefix(p.src[p.pos:], "=>") {
		p.pos += 2
		return true
	}
	if p.src[p.pos] == ':' || p.src[p.pos] == '=' {
		p.pos++
		return true
	}
	return false
}

func (p *tjsParser) parseWord() (string, bool) {
	start := p.pos
	for p.pos < len(p.src) && isTJSIdent(p.src[p.pos]) {
		p.pos++
	}
	if p.pos == start {
		return "", false
	}
	return p.src[start:p.pos], true
}

func (p *tjsParser) parseNumber() (string, bool) {
	start := p.pos
	for p.pos < len(p.src) && isTJSNumberChar(p.src[p.pos]) {
		p.pos++
	}
	lit := p.src[start:p.pos]
	hasDigit := false
	for i := 0; i < len(lit); i++ {
		if lit[i] >= '0' && lit[i] <= '9' {
			hasDigit = true
			break
		}
	}
	if !hasDigit {
		p.fail("TJS 数字认不出，摘要可能不完整")
		return "", false
	}
	return lit, true
}

func hexDigit(c byte) (int, bool) {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0'), true
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10, true
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10, true
	}
	return 0, false
}

// parseString 读带引号的字符串，处理 TJS 的常见转义。\xNN、\uNNNN 按字符写回；
// 不认识的转义就把反斜杠去掉、留下那个字符（TJS 里 \' 常出现在双引号串里）。
func (p *tjsParser) parseString() (string, bool) {
	quote := p.src[p.pos]
	p.pos++
	var b strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == quote {
			p.pos++
			return b.String(), true
		}
		if c != '\\' {
			b.WriteByte(c)
			p.pos++
			continue
		}
		p.pos++
		if p.eof() {
			p.fail("TJS 字符串不完整，摘要可能不完整")
			return b.String(), false
		}
		e := p.src[p.pos]
		p.pos++
		switch e {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'v':
			b.WriteByte('\v')
		case 'a':
			b.WriteByte('\a')
		case '0':
			b.WriteByte(0)
		case '\\', '"', '\'':
			b.WriteByte(e)
		case '\n':
			// 续行：反斜杠加换行什么也不产出
		case 'x', 'u':
			want := 2
			if e == 'u' {
				want = 4
			}
			v, n := 0, 0
			for n < want && !p.eof() {
				d, ok := hexDigit(p.src[p.pos])
				if !ok {
					break
				}
				v = v*16 + d
				p.pos++
				n++
			}
			if n == 0 {
				b.WriteByte(e)
			} else {
				b.WriteRune(rune(v))
			}
		default:
			b.WriteByte(e)
		}
	}
	p.fail("TJS 字符串没有结束，摘要可能不完整")
	return b.String(), false
}

// skipValue 吃掉一个值但不建节点；用于预算用完、字段数超限或被裁掉的字段。
func (p *tjsParser) skipValue(depth int) bool {
	if depth > 64 {
		p.fail("TJS 嵌套太深，摘要可能不完整")
		return false
	}
	p.skipSpace()
	p.skipConst()
	p.skipSpace()
	if p.eof() {
		p.fail("TJS 内容不完整，摘要可能不完整")
		return false
	}
	c := p.src[p.pos]
	switch {
	case c == '%' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '[':
		_, ok := p.skipObjectCount(depth)
		return ok
	case c == '[':
		_, ok := p.skipListCount(depth)
		return ok
	case c == '"' || c == '\'':
		_, ok := p.skipString()
		return ok
	case c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9'):
		_, ok := p.skipNumber()
		return ok
	default:
		_, ok := p.parseWord()
		if !ok {
			p.fail("TJS 里有认不出的内容，摘要可能不完整")
			return false
		}
		return true
	}
}

func (p *tjsParser) skipString() (int, bool) {
	quote := p.src[p.pos]
	p.pos++
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		p.pos++
		if c == quote {
			return 0, true
		}
		if c == '\\' && !p.eof() {
			p.pos++
		}
	}
	p.fail("TJS 字符串没有结束，摘要可能不完整")
	return 0, false
}

func (p *tjsParser) skipNumber() (int, bool) {
	start := p.pos
	for p.pos < len(p.src) && isTJSNumberChar(p.src[p.pos]) {
		p.pos++
	}
	if p.pos == start {
		p.fail("TJS 数字认不出，摘要可能不完整")
		return 0, false
	}
	return 0, true
}

// skipListCount 跳过 [...] 并返回直接项数（开头的 [ 也在这里读）。
func (p *tjsParser) skipListCount(depth int) (int, bool) {
	if p.eof() || p.src[p.pos] != '[' {
		p.fail("TJS 列表认不出，摘要可能不完整")
		return 0, false
	}
	p.pos++
	count := 0
	for {
		p.skipSpace()
		if p.eof() {
			p.fail("TJS 内容不完整，摘要可能不完整")
			return count, false
		}
		if p.src[p.pos] == ']' {
			p.pos++
			return count, true
		}
		if !p.skipValue(depth + 1) {
			return count, false
		}
		count++
		p.skipSpace()
		if p.eof() {
			p.fail("TJS 内容不完整，摘要可能不完整")
			return count, false
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
		case ']':
			p.pos++
			return count, true
		default:
			p.fail("TJS 列表里有多余的内容，摘要可能不完整")
			return count, false
		}
	}
}

// skipObjectCount 跳过 %[ ... ] 并返回直接字段数（不建节点）。
func (p *tjsParser) skipObjectCount(depth int) (int, bool) {
	if p.pos+1 >= len(p.src) || p.src[p.pos] != '%' || p.src[p.pos+1] != '[' {
		p.fail("TJS 字典认不出，摘要可能不完整")
		return 0, false
	}
	p.pos += 2
	count := 0
	for {
		p.skipSpace()
		if p.eof() {
			p.fail("TJS 内容不完整，摘要可能不完整")
			return count, false
		}
		if p.src[p.pos] == ']' {
			p.pos++
			return count, true
		}
		if _, ok := p.parseKey(); !ok {
			return count, false
		}
		p.skipSpace()
		if !p.consumeSep() {
			p.fail("TJS 字典里缺少 =>，摘要可能不完整")
			return count, false
		}
		if !p.skipValue(depth + 1) {
			return count, false
		}
		count++
		p.skipSpace()
		if p.eof() {
			p.fail("TJS 内容不完整，摘要可能不完整")
			return count, false
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
		case ']':
			p.pos++
			return count, true
		default:
			p.fail("TJS 字典里有多余的内容，摘要可能不完整")
			return count, false
		}
	}
}

// parseCounted 读一个要被裁掉的字段，只留下条数。historyData 是对象，数它 data 数组里的对话条数。
func (p *tjsParser) parseCounted(name string, trim ksdTrim, depth int) (Node, bool) {
	p.budget--
	p.skipSpace()
	p.skipConst()
	p.skipSpace()
	if p.eof() {
		p.fail("TJS 内容不完整，摘要可能不完整")
		return Node{}, false
	}
	preview := "已裁掉，只保留条数"
	if name == "history" || name == "historyData" {
		preview = "对话历史未列出"
	}
	if trim == ksdHistoryData {
		n, ok := p.skipHistoryData(depth)
		if !ok {
			return Node{}, false
		}
		return Node{Name: name, Kind: List, Count: n, More: n, Preview: "对话历史未列出"}, true
	}
	switch {
	case p.src[p.pos] == '[':
		n, ok := p.skipListCount(depth)
		if !ok {
			return Node{}, false
		}
		return Node{Name: name, Kind: List, Count: n, More: n, Preview: preview}, true
	case p.src[p.pos] == '%' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '[':
		n, ok := p.skipObjectCount(depth)
		if !ok {
			return Node{}, false
		}
		return Node{Name: name, Kind: Object, Count: n, More: n, Preview: "已裁掉，只保留字段数"}, true
	default:
		if !p.skipValue(depth) {
			return Node{}, false
		}
		return Node{Name: name, Kind: List, Count: 0, More: 0, Preview: "已裁掉"}, true
	}
}

// skipHistoryData 数 historyData.data 数组里有多少条（对话历史），其余字段跳过去。
func (p *tjsParser) skipHistoryData(depth int) (int, bool) {
	if p.pos+1 >= len(p.src) || p.src[p.pos] != '%' || p.src[p.pos+1] != '[' {
		// 不是预期的对象：可能是直接一个数组，按数组数。
		if !p.eof() && p.src[p.pos] == '[' {
			return p.skipListCount(depth)
		}
		if !p.skipValue(depth) {
			return 0, false
		}
		return 0, true
	}
	p.pos += 2
	count := 0
	for {
		p.skipSpace()
		if p.eof() {
			p.fail("TJS 内容不完整，摘要可能不完整")
			return count, false
		}
		if p.src[p.pos] == ']' {
			p.pos++
			return count, true
		}
		key, ok := p.parseKey()
		if !ok {
			return count, false
		}
		p.skipSpace()
		if !p.consumeSep() {
			p.fail("TJS 字典里缺少 =>，摘要可能不完整")
			return count, false
		}
		p.skipSpace()
		if key == "data" {
			p.skipConst()
			p.skipSpace()
			if !p.eof() && p.src[p.pos] == '[' {
				n, ok := p.skipListCount(depth + 1)
				if !ok {
					return count, false
				}
				count = n
			} else if !p.skipValue(depth + 1) {
				return count, false
			}
		} else if !p.skipValue(depth + 1) {
			return count, false
		}
		p.skipSpace()
		if p.eof() {
			p.fail("TJS 内容不完整，摘要可能不完整")
			return count, false
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
		case ']':
			p.pos++
			return count, true
		default:
			p.fail("TJS 字典里有多余的内容，摘要可能不完整")
			return count, false
		}
	}
}

// finish 算出一个容器的没列出来项数和一句话预览。
func (p *tjsParser) finish(n *Node) {
	n.More = n.Count - len(n.Children)
	if n.More < 0 {
		n.More = 0
	}
	if n.Kind == Object || n.Kind == List {
		if n.Value == "…" {
			return
		}
		finishPreview(n)
	}
}

// ---------- 整理成好用的摘要 ----------

// organizeKSD 把 KSD 存档的原始 TJS 树整理成以进度为主的树；不是存档结构（比如设置的 KSD）
// 就原样返回。第二个返回值表示是否按存档整理过（决定概要用手工挑法还是通用挑法）。
func organizeKSD(raw *Node) (*Node, bool) {
	if raw == nil || raw.Kind != Object {
		return raw, false
	}
	core := childNode(raw, "core")
	if core == nil || core.Kind != Object {
		return raw, false
	}
	// 只有带这些核心字段的才是存档；其它同样是 %[ ... ] 的 KSD 不改结构。
	if childNode(core, "currentPageName") == nil && childNode(core, "playTime") == nil &&
		childNode(core, "storeTime") == nil && childNode(core, "bookMarkInfo") == nil &&
		childNode(core, "scenePlayer") == nil && childNode(core, "currentStorage") == nil {
		return raw, false
	}

	top := Node{Kind: Object}
	seen := map[string]bool{}
	add := func(n Node) {
		if n.Kind == "" || n.Name == "" || seen[n.Name] {
			return
		}
		seen[n.Name] = true
		top.Children = append(top.Children, n)
	}

	if ch := chapterText(childNode(core, "currentPageName")); ch != "" {
		add(Node{Name: "chapter", Kind: Text, Value: clip(ch)})
	}
	if n := childNode(core, "playTime"); isKSDLeaf(n) {
		add(Node{Name: "playTime", Kind: n.Kind, Value: n.Value})
	}
	if n := childNode(core, "storeTime"); isKSDLeaf(n) {
		add(Node{Name: "storeTime", Kind: n.Kind, Value: n.Value})
		if t := ksdTimeText(n.Value); t != "" {
			add(Node{Name: "savedAt", Kind: Text, Value: t})
		}
	}
	if n := childNode(core, "bookMarkInfo"); n != nil {
		if lt := childNode(n, "lastText"); isKSDLeaf(lt) {
			add(Node{Name: "lastText", Kind: lt.Kind, Value: lt.Value})
		}
	}
	user := childNode(raw, "user")
	if n := childNode(user, "currentChartPos"); isKSDLeaf(n) {
		add(Node{Name: "currentChartPos", Kind: n.Kind, Value: n.Value})
	}
	scenePlayer := childNode(core, "scenePlayer")
	if n := childNode(scenePlayer, "scene"); isKSDLeaf(n) {
		add(Node{Name: "scene", Kind: n.Kind, Value: n.Value})
	}
	if user != nil && user.Kind == Object {
		add(organizeUser(*user))
	}
	if n := childNode(raw, "id"); isKSDLeaf(n) {
		add(Node{Name: "id", Kind: n.Kind, Value: n.Value})
	}
	if c := organizeCore(*core); c.Count > 0 || len(c.Children) > 0 {
		add(c)
	}
	// 不认识的顶层字段留着，方便展开看。
	for i := range raw.Children {
		c := raw.Children[i]
		switch c.Name {
		case "history", "core", "user", "id":
			continue
		}
		add(c)
	}
	if h := childNode(raw, "history"); h != nil {
		add(*h)
	}

	top.Count = len(top.Children)
	top.More = 0
	finishPreview(&top)
	return &top, true
}

// organizeCore 留下 core 里还有用的状态字段，把渲染/消息层/音频这些杂项裁掉；
// 提到顶层的 currentPageName、playTime、storeTime 不重复放。常用的排前面。
func organizeCore(core Node) Node {
	drop := map[string]bool{
		"renderMsg": true, "foreMessageLayers": true, "backMessageLayers": true,
		"se": true, "bgm": true, "autoface": true, "mainConductor": true, "movies": true,
	}
	lifted := map[string]bool{"currentPageName": true, "playTime": true, "storeTime": true}
	preferred := []string{"bookMarkInfo", "scenePlayer", "currentLabel", "currentLabelPage", "currentStorage", "currentPage", "currentNum"}
	out := Node{Name: "core", Kind: Object}
	added := map[string]bool{}
	add := func(c Node) {
		if c.Name == "" || added[c.Name] || drop[c.Name] || lifted[c.Name] {
			return
		}
		added[c.Name] = true
		if c.Name == "scenePlayer" && c.Kind == Object {
			c = organizeScenePlayer(c)
		}
		out.Children = append(out.Children, c)
	}
	for _, name := range preferred {
		for i := range core.Children {
			if core.Children[i].Name == name {
				add(core.Children[i])
				break
			}
		}
	}
	for i := range core.Children {
		add(core.Children[i])
	}
	out.Count = len(out.Children)
	out.More = 0
	finishPreview(&out)
	return out
}

// organizeScenePlayer 把场景本体和进度排前面，历史列表（只留条数）放后面。
func organizeScenePlayer(sp Node) Node {
	out := Node{Name: sp.Name, Kind: Object}
	added := map[string]bool{}
	add := func(c Node) {
		if c.Name == "" || added[c.Name] {
			return
		}
		added[c.Name] = true
		out.Children = append(out.Children, c)
	}
	for _, name := range []string{"scene", "point", "histories", "historyOfStore"} {
		for i := range sp.Children {
			if sp.Children[i].Name == name {
				add(sp.Children[i])
				break
			}
		}
	}
	for i := range sp.Children {
		add(sp.Children[i])
	}
	out.Count = sp.Count
	if out.Count < len(out.Children) {
		out.Count = len(out.Children)
	}
	out.More = out.Count - len(out.Children)
	finishPreview(&out)
	return out
}

// organizeUser 把路线标记和当前进度排在前面；user 本身很小，其余选择标记和选项信息都留着。
func organizeUser(user Node) Node {
	out := Node{Name: user.Name, Kind: Object}
	added := map[string]bool{}
	add := func(c Node) {
		if c.Name == "" || added[c.Name] {
			return
		}
		added[c.Name] = true
		out.Children = append(out.Children, c)
	}
	for _, name := range []string{"currentChartPos", "yos", "mur", "len", "mak", "sub", "selectTotalCount", "selectDoneFlag", "selectInfos"} {
		for i := range user.Children {
			if user.Children[i].Name == name {
				add(user.Children[i])
				break
			}
		}
	}
	for i := range user.Children {
		add(user.Children[i])
	}
	out.Count = user.Count
	if out.Count < len(out.Children) {
		out.Count = len(out.Children)
	}
	out.More = out.Count - len(out.Children)
	finishPreview(&out)
	return out
}

func childNode(n *Node, name string) *Node {
	if n == nil || n.Kind != Object {
		return nil
	}
	for i := range n.Children {
		if n.Children[i].Name == name {
			return &n.Children[i]
		}
	}
	return nil
}

func isKSDLeaf(n *Node) bool {
	return n != nil && (n.Kind == Scalar || n.Kind == Text) && strings.TrimSpace(n.Value) != ""
}

// chapterText 把 currentPageName 里的章节名去重后拼起来；值是数组或单个字符串都认。
func chapterText(n *Node) string {
	if n == nil {
		return ""
	}
	var vals []string
	seen := map[string]bool{}
	addVal := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		vals = append(vals, s)
	}
	switch n.Kind {
	case Text, Scalar:
		addVal(n.Value)
	case List:
		for _, c := range n.Children {
			if c.Kind == Text || c.Kind == Scalar {
				addVal(c.Value)
			}
		}
	}
	return strings.Join(vals, " / ")
}

// ksdTimeText 把毫秒时间戳变成本地时间；明显不是合理年份的就不显示（有的字段其实是别的意思）。
func ksdTimeText(v string) string {
	ms, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil || ms <= 0 {
		return ""
	}
	t := time.UnixMilli(ms).Local()
	if t.Year() < 2000 || t.Year() > 2100 {
		return ""
	}
	return t.Format("2006-01-02 15:04:05")
}

// ksdSaveBrief 给 KSD 存档手工挑概况：章节、游戏时间、存档时间（原值和看得懂的本地时间）、
// 最近一句对话、当前路线进度。缺的项再用通用的按字段名挑法补上。
func ksdSaveBrief(root *Node) ([]Brief, int) {
	byName := map[string]*Node{}
	for i := range root.Children {
		byName[root.Children[i].Name] = &root.Children[i]
	}
	used := map[string]bool{}
	var brief []Brief
	keepRaw := map[string]bool{"playTime": true, "storeTime": true}
	for _, name := range []string{"chapter", "playTime", "storeTime", "savedAt", "lastText", "currentChartPos"} {
		if len(brief) >= briefLimit {
			break
		}
		n := byName[name]
		if n == nil {
			continue
		}
		b, ok := ksdBriefItem(*n, keepRaw[name])
		if !ok {
			continue
		}
		used[name] = true
		brief = append(brief, b)
	}
	if len(brief) < briefLimit {
		var rest []fieldInfo
		for _, c := range root.Children {
			if used[c.Name] {
				continue
			}
			rest = append(rest, fieldInfo{Name: c.Name, Kind: c.Kind, Value: c.Value, Count: c.Count})
		}
		extra, _ := pickBrief(rest, len(rest))
		for _, b := range extra {
			if len(brief) >= briefLimit {
				break
			}
			if used[b.Name] {
				continue
			}
			used[b.Name] = true
			brief = append(brief, b)
		}
	}
	hidden := root.Count - len(brief)
	if hidden < 0 {
		hidden = 0
	}
	return brief, hidden
}

func ksdBriefItem(n Node, keepRaw bool) (Brief, bool) {
	b := Brief{Name: n.Name, Kind: n.Kind}
	switch n.Kind {
	case Scalar, Text:
		v := strings.TrimSpace(n.Value)
		if v == "" {
			return b, false
		}
		if utf8.RuneCountInString(v) > 40 {
			return b, false
		}
		if !keepRaw && opaqueValue(v) {
			return b, false
		}
		b.Value = shortNumber(v)
		return b, true
	case List, Object:
		b.Count = n.Count
		return b, true
	}
	return b, false
}
