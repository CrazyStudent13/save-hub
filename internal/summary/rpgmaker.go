package summary

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// parseRPGMaker 认 RPG Maker MV/MZ 的存档：
//   - MZ 的 .rmmzsave：JSON 用 pako/zlib 压缩后，把每个字节当成一个 Latin-1 字符再按 UTF-8 写进文件；
//   - MV 的 .rpgsave：JSON 用 LZString.compressToBase64 压缩成一串 Base64 文本。
//
// 解出来后必须是 JSON 对象或数组才认，避免把普通 Base64 文本误当成存档。
func parseRPGMaker(data []byte) (Result, bool) {
	raw, variant, ok := rpgUnpack(data)
	if !ok {
		return Result{}, false
	}
	root, note, ok := parseJSON(raw)
	if !ok {
		return Result{}, false
	}
	res := parsed(FormatRPGMaker, &root, note, false)
	res.Note = "已解开 RPG Maker " + variant + " 存档压缩"
	if root.Kind == Object {
		res.Brief, res.Hidden = rpgMakerBrief(&root)
	}
	return res, true
}

// UnpackRPGMaker 解开 RPG Maker MV/MZ 存档压缩，返回原始 JSON 字节和引擎版本（MV / MZ）。
func UnpackRPGMaker(data []byte) ([]byte, string, bool) {
	return rpgUnpack(data)
}

// PackRPGMaker 按引擎版本重新压缩 RPG Maker 存档：
// MV 用 LZString.compressToBase64；MZ 用 zlib 压缩后把每个字节当成 Latin-1 字符写成 UTF-8。
func PackRPGMaker(raw []byte, variant string) ([]byte, error) {
	switch strings.ToUpper(variant) {
	case "MV":
		return []byte(lzStringCompressBase64(raw)), nil
	case "MZ":
		var buf bytes.Buffer
		zw := zlib.NewWriter(&buf)
		if _, err := zw.Write(raw); err != nil {
			zw.Close()
			return nil, err
		}
		if err := zw.Close(); err != nil {
			return nil, err
		}
		var sb strings.Builder
		sb.Grow(buf.Len() * 2)
		for _, b := range buf.Bytes() {
			sb.WriteRune(rune(b))
		}
		return []byte(sb.String()), nil
	default:
		return nil, fmt.Errorf("不支持的 RPG Maker 版本：%s", variant)
	}
}

// rpgUnpack 返回解压后的 JSON 字节和引擎版本（MV / MZ）。
func rpgUnpack(data []byte) ([]byte, string, bool) {
	// MZ：先把 UTF-8 解码回字节，再 zlib 解压。
	if raw, ok := utf8ToLatin1Bytes(data); ok {
		if out, ok := inflateRPG(raw); ok && looksJSON(out) {
			return out, "MZ", true
		}
	}
	// 有些版本或插件可能直接写原始 zlib 字节（没有经过 UTF-8 包一层）。
	if out, ok := inflateRPG(data); ok && looksJSON(out) {
		return out, "MZ", true
	}
	// MV：Base64 文本的 LZString。
	if text, ok := lzStringDecompressBase64(data); ok && looksJSON([]byte(text)) {
		return []byte(text), "MV", true
	}
	return nil, "", false
}

func looksJSON(data []byte) bool {
	t := bytes.TrimSpace(data)
	return len(t) > 0 && (t[0] == '{' || t[0] == '[')
}

// utf8ToLatin1Bytes 把「每个原始字节被当成 Latin-1 字符再写成 UTF-8」的文本还原成字节。
// 只要有一个字符超过 U+00FF 或不是合法 UTF-8，就不走这条路。
func utf8ToLatin1Bytes(data []byte) ([]byte, bool) {
	if len(data) == 0 || !utf8.Valid(data) {
		return nil, false
	}
	out := make([]byte, 0, len(data))
	for _, r := range string(data) {
		if r > 0xff {
			return nil, false
		}
		out = append(out, byte(r))
	}
	return out, true
}

// inflateRPG 解 zlib / gzip，上限沿用 GVAS 的 64MB。
func inflateRPG(data []byte) ([]byte, bool) {
	if len(data) < 2 {
		return nil, false
	}
	var r io.Reader
	if data[0] == 0x1f && data[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, false
		}
		out, err := io.ReadAll(io.LimitReader(zr, maxUnpacked+1))
		zr.Close()
		if err != nil || len(out) > maxUnpacked {
			return nil, false
		}
		return out, true
	}
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	defer zr.Close()
	r = zr
	out, err := io.ReadAll(io.LimitReader(r, maxUnpacked+1))
	if err != nil || len(out) > maxUnpacked {
		return nil, false
	}
	return out, true
}

// lzStringCompressBase64 是 lz-string 1.x 的 compressToBase64：把输入当 UTF-16
// code units，按 LSB-first 的 6 位字写入，输出 Base64 文本并按长度补 '='。
func lzStringCompressBase64(raw []byte) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="
	units := utf16.Encode([]rune(string(raw)))
	w := newLZStringWriter(alphabet)
	dict := map[string]int{}
	toCreate := map[string]bool{}
	dictSize := 3
	numBits := 2
	enlargeIn := 2

	unitKey := func(u uint16) string {
		return string([]byte{byte(u), byte(u >> 8)})
	}
	emitLiteral := func(key string, first uint16) {
		if first < 256 {
			w.writeBits(0, numBits)
			w.writeBits(int(first), 8)
		} else {
			w.writeBits(1, numBits)
			w.writeBits(int(first), 16)
		}
		enlargeIn--
		if enlargeIn == 0 {
			enlargeIn = 1 << numBits
			numBits++
		}
		delete(toCreate, key)
	}

	contextW := ""
	var contextWFirst uint16
	for _, c := range units {
		cKey := unitKey(c)
		if _, ok := dict[cKey]; !ok {
			dict[cKey] = dictSize
			dictSize++
			toCreate[cKey] = true
		}
		wc := contextW + cKey
		if _, ok := dict[wc]; ok {
			if contextW == "" {
				contextWFirst = c
			}
			contextW = wc
			continue
		}
		if toCreate[contextW] {
			emitLiteral(contextW, contextWFirst)
		} else {
			w.writeBits(dict[contextW], numBits)
		}
		enlargeIn--
		if enlargeIn == 0 {
			enlargeIn = 1 << numBits
			numBits++
		}
		dict[wc] = dictSize
		dictSize++
		contextW = cKey
		contextWFirst = c
	}
	if contextW != "" {
		if toCreate[contextW] {
			emitLiteral(contextW, contextWFirst)
		} else {
			w.writeBits(dict[contextW], numBits)
		}
		enlargeIn--
		if enlargeIn == 0 {
			enlargeIn = 1 << numBits
			numBits++
		}
	}
	w.writeBits(2, numBits)
	w.flush()

	out := string(w.data)
	switch len(out) % 4 {
	case 1:
		out += "==="
	case 2:
		out += "=="
	case 3:
		out += "="
	}
	return out
}

type lzStringWriter struct {
	alphabet []byte
	bits     int
	data     []byte
	val      int
	pos      int
}

func newLZStringWriter(alphabet string) *lzStringWriter {
	return &lzStringWriter{alphabet: []byte(alphabet), bits: 6}
}

func (w *lzStringWriter) writeBit(bit int) {
	w.val = (w.val << 1) | bit
	if w.pos == w.bits-1 {
		w.data = append(w.data, w.alphabet[w.val])
		w.val = 0
		w.pos = 0
		return
	}
	w.pos++
}

func (w *lzStringWriter) writeBits(value, count int) {
	for i := 0; i < count; i++ {
		w.writeBit(value & 1)
		value >>= 1
	}
}

func (w *lzStringWriter) flush() {
	for {
		w.val <<= 1
		if w.pos == w.bits-1 {
			w.data = append(w.data, w.alphabet[w.val])
			w.val = 0
			w.pos = 0
			return
		}
		w.pos++
	}
}

// lzStringDecompressBase64 解 lz-string 的 compressToBase64。算法照 lz-string 1.x 的
// decompressFromBase64 实现：每个 Base64 字符是 6 位的值，按 LSB-first 位流读取。
func lzStringDecompressBase64(data []byte) (string, bool) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="
	text := strings.TrimSpace(string(data))
	if len(text) < 4 {
		return "", false
	}
	values := make([]int, 0, len(text))
	for _, c := range text {
		if c == '\n' || c == '\r' || c == ' ' || c == '\t' {
			continue
		}
		idx := strings.IndexRune(alphabet, c)
		if idx < 0 {
			return "", false
		}
		values = append(values, idx)
	}
	if len(values) < 4 {
		return "", false
	}
	units, ok := lzStringDecompress(values, 32)
	if !ok {
		return "", false
	}
	return string(utf16.Decode(units)), true
}

// lzStringDecompress 是 lz-string 的 _decompress。reset 是每个输入值的位宽：
// Base64 字符是 6 位（reset=32，位掩码从 32 到 1）。
func lzStringDecompress(values []int, reset int) ([]uint16, bool) {
	val := values[0]
	index := 1
	pos := reset
	readBit := func() int {
		if pos == 0 {
			pos = reset
			if index < len(values) {
				val = values[index]
			} else {
				val = 0
			}
			index++
		}
		b := 0
		if val&pos != 0 {
			b = 1
		}
		pos >>= 1
		return b
	}
	readBits := func(n int) int {
		out := 0
		for i := 0; i < n; i++ {
			if readBit() == 1 {
				out |= 1 << i
			}
		}
		return out
	}

	dict := make([][]uint16, 4)
	for i := 0; i < 3; i++ {
		dict[i] = []uint16{uint16(i)}
	}
	enlargeIn := 4
	dictSize := 4
	numBits := 3
	var c []uint16
	switch next := readBits(2); next {
	case 0:
		c = []uint16{uint16(readBits(8))}
	case 1:
		c = []uint16{uint16(readBits(16))}
	case 2:
		return nil, true // lz-string 表示的整数 2 是空串
	default:
		return nil, false
	}
	dict[3] = c
	w := c
	result := append([]uint16{}, c...)

	for {
		if index > len(values) {
			return nil, false
		}
		code := readBits(numBits)
		if code == 0 || code == 1 {
			var v uint16
			if code == 0 {
				v = uint16(readBits(8))
			} else {
				v = uint16(readBits(16))
			}
			dict = append(dict, []uint16{v})
			code = dictSize
			dictSize++
			enlargeIn--
		} else if code == 2 {
			return result, true
		}
		if enlargeIn == 0 {
			enlargeIn = 1 << numBits
			numBits++
		}
		var entry []uint16
		if code < len(dict) {
			entry = dict[code]
		} else if code == dictSize {
			entry = append(append([]uint16{}, w...), w[0])
		} else {
			return nil, false
		}
		result = append(result, entry...)
		next := append(append([]uint16{}, w...), entry[0])
		dict = append(dict, next)
		dictSize++
		enlargeIn--
		w = entry
		if enlargeIn == 0 {
			enlargeIn = 1 << numBits
			numBits++
		}
	}
}

// rpgMakerBrief 从 RPG Maker 的存档树里挑出玩家关心的几项：队伍/角色等级、游戏时间、
// 地图、金钱、战斗/存档次数。字段都在 system/party/map/actors 这些顶层对象下面，
// 通用 pickBrief 看不到，所以这里单独取。
func rpgMakerBrief(root *Node) ([]Brief, int) {
	if root == nil || root.Kind != Object {
		return nil, 0
	}
	var items []Brief
	add := func(b Brief) {
		if len(items) < briefLimit && b.Value != "" {
			items = append(items, b)
		}
	}
	if sys := nodeChild(root, "system"); sys != nil {
		if frames := nodeInt(nodeChild(sys, "_framesOnSave")); frames > 0 {
			add(Brief{Name: "playTime", Kind: Text, Value: formatFrames(frames)})
		}
	}
	if acts := nodeChild(root, "actors"); acts != nil {
		if data := nodeChild(acts, "_data"); data != nil {
			var parts []string
			for _, a := range data.Children {
				if a.Kind != Object {
					continue
				}
				name := strings.TrimSpace(nodeText(nodeChild(&a, "_name")))
				lv := nodeInt(nodeChild(&a, "_level"))
				if name == "" {
					continue
				}
				if lv > 0 {
					parts = append(parts, name+" Lv"+strconv.FormatInt(lv, 10))
				} else {
					parts = append(parts, name)
				}
				if len(parts) >= 4 {
					break
				}
			}
			if len(parts) > 0 {
				add(Brief{Name: "actors", Kind: Text, Value: strings.Join(parts, "、")})
			}
		}
	}
	if party := nodeChild(root, "party"); party != nil {
		if gold := nodeInt(nodeChild(party, "_gold")); nodeChild(party, "_gold") != nil {
			add(Brief{Name: "gold", Kind: Scalar, Value: strconv.FormatInt(gold, 10)})
		}
	}
	if m := nodeChild(root, "map"); m != nil {
		if id := nodeInt(nodeChild(m, "_mapId")); nodeChild(m, "_mapId") != nil {
			add(Brief{Name: "map", Kind: Scalar, Value: strconv.FormatInt(id, 10)})
		}
	}
	if sys := nodeChild(root, "system"); sys != nil {
		battles := nodeInt(nodeChild(sys, "_battleCount"))
		if nodeChild(sys, "_battleCount") != nil {
			val := strconv.FormatInt(battles, 10)
			if wins := nodeInt(nodeChild(sys, "_winCount")); nodeChild(sys, "_winCount") != nil {
				val += " 场（胜 " + strconv.FormatInt(wins, 10) + "）"
			} else {
				val += " 场"
			}
			add(Brief{Name: "battles", Kind: Text, Value: val})
		}
	}
	hidden := root.Count - len(items)
	if hidden < 0 {
		hidden = 0
	}
	return items, hidden
}

func nodeChild(n *Node, name string) *Node {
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

func nodeText(n *Node) string {
	if n == nil {
		return ""
	}
	return n.Value
}

func nodeInt(n *Node) int64 {
	if n == nil {
		return 0
	}
	v, err := strconv.ParseInt(strings.TrimSpace(n.Value), 10, 64)
	if err != nil {
		f, ferr := strconv.ParseFloat(strings.TrimSpace(n.Value), 64)
		if ferr != nil {
			return 0
		}
		return int64(f)
	}
	return v
}

// formatFrames 把 RPG Maker 的帧数按 60fps 换成 时:分:秒。
func formatFrames(frames int64) string {
	secs := frames / 60
	if secs < 0 {
		secs = 0
	}
	h := secs / 3600
	m := secs % 3600 / 60
	s := secs % 60
	out := ""
	if h > 0 {
		out += strconv.FormatInt(h, 10) + ":"
	}
	if m < 10 {
		out += "0"
	}
	out += strconv.FormatInt(m, 10) + ":"
	if s < 10 {
		out += "0"
	}
	out += strconv.FormatInt(s, 10)
	return out
}
