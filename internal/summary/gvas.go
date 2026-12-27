package summary

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// FormatGVAS 是虚幻引擎（UE4/UE5）SaveGame 的二进制格式：文件头是 GVAS，后面是一串带名字和类型的属性。
const FormatGVAS = "gvas"

// 压缩包裹最多解出这么多字节；再大就不看了。
const maxUnpacked = 64 << 20

// gvasReader 是在字节上按小端读的游标。
type gvasReader struct {
	data []byte
	pos  int
}

func (r *gvasReader) left() int { return len(r.data) - r.pos }

func (r *gvasReader) take(n int) ([]byte, bool) {
	if n < 0 || r.left() < n {
		return nil, false
	}
	b := r.data[r.pos : r.pos+n]
	r.pos += n
	return b, true
}

func (r *gvasReader) i32() (int32, bool) {
	b, ok := r.take(4)
	if !ok {
		return 0, false
	}
	return int32(binary.LittleEndian.Uint32(b)), true
}

func (r *gvasReader) u64() (uint64, bool) {
	b, ok := r.take(8)
	if !ok {
		return 0, false
	}
	return binary.LittleEndian.Uint64(b), true
}

// fstr 读 UE 的 FString：int32 长度（含结尾的 NUL），正数是 UTF-8/ASCII，负数是 UTF-16。
func (r *gvasReader) fstr() (string, bool) {
	n, ok := r.i32()
	if !ok || n == 0 {
		return "", ok
	}
	if n > 0 {
		if n > 1<<20 {
			return "", false
		}
		b, ok := r.take(int(n))
		if !ok {
			return "", false
		}
		return strings.TrimRight(string(b), "\x00"), true
	}
	if n == math.MinInt32 {
		return "", false
	}
	cnt := int(-n)
	if cnt > 1<<19 {
		return "", false
	}
	b, ok := r.take(cnt * 2)
	if !ok {
		return "", false
	}
	u := make([]uint16, cnt)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return strings.TrimRight(string(utf16.Decode(u)), "\x00"), true
}

// gvasProp 是一个属性解析出来的中间结果。
type gvasProp struct {
	node    Node
	visible bool // 太像缩略图/大块数据的不要
}

// parseGVAS 读一个 UE SaveGame 解压后的内容。只读顶层的属性；嵌套容器只给名字和项数。
func parseGVAS(data []byte) (Result, bool) {
	if len(data) < 32 || string(data[:4]) != "GVAS" {
		return Result{}, false
	}
	r := &gvasReader{data: data, pos: 4}
	// SaveGameFileVersion、PackageFileVersionUE4。
	if _, ok := r.i32(); !ok {
		return Result{}, false
	}
	if _, ok := r.i32(); !ok {
		return Result{}, false
	}
	// 引擎版本：major、minor、patch（uint16），changelist（uint32），branch（FString）。
	if _, ok := r.take(6); !ok {
		return Result{}, false
	}
	if _, ok := r.take(4); !ok {
		return Result{}, false
	}
	if _, ok := r.fstr(); !ok {
		return Result{}, false
	}
	// 自定义版本列表：格式、数量，每项 16 字节 GUID + int32 版本号。
	if _, ok := r.i32(); !ok {
		return Result{}, false
	}
	cnt, ok := r.i32()
	if !ok || cnt < 0 || cnt > 4096 {
		return Result{}, false
	}
	if _, ok := r.take(int(cnt) * 20); !ok {
		return Result{}, false
	}
	className, ok := r.fstr()
	if !ok || className == "" {
		return Result{}, false
	}
	// 有些存档的类名后面有 4 个零字节。
	for {
		save := r.pos
		if v, ok := r.i32(); !ok {
			return Result{}, false
		} else if v != 0 {
			r.pos = save
			break
		}
	}

	root := Node{Kind: Object, Value: shortClassName(className)}
	var note string
	for {
		if r.left() <= 0 {
			break
		}
		name, ok := r.fstr()
		if !ok {
			note = "文件后面有认不出的内容，摘要可能不完整"
			break
		}
		if name == "" {
			continue
		}
		if name == "None" {
			break
		}
		typ, ok := r.fstr()
		if !ok {
			note = "文件后面有认不出的内容，摘要可能不完整"
			break
		}
		size, ok := r.i32()
		if !ok || size < 0 {
			note = "文件后面有认不出的内容，摘要可能不完整"
			break
		}
		if _, ok := r.i32(); !ok { // arrayIndex
			note = "文件后面有认不出的内容，摘要可能不完整"
			break
		}
		var extra string
		switch typ {
		case "StructProperty":
			extra, ok = r.fstr()
			if ok {
				_, ok = r.take(16)
			}
		case "BoolProperty":
			var b []byte
			b, ok = r.take(1)
			if ok {
				if b[0] != 0 {
					extra = "1"
				} else {
					extra = "0"
				}
			}
		case "ByteProperty", "EnumProperty":
			extra, ok = r.fstr()
		case "ArrayProperty":
			extra, ok = r.fstr()
		case "MapProperty":
			extra, ok = r.fstr()
			if ok {
				_, ok = r.fstr()
			}
		case "SetProperty":
			extra, ok = r.fstr()
		case "IntProperty", "Int8Property", "Int16Property", "Int64Property",
			"UInt16Property", "UInt32Property", "UInt64Property",
			"FloatProperty", "DoubleProperty", "StrProperty", "NameProperty", "TextProperty":
		default:
			// 认不出的属性类型，不知道它还有没有额外头；停在这里，已经读到的留着。
			note = "文件后面有认不出的内容，摘要可能不完整"
			ok = false
		}
		if !ok {
			if note == "" {
				note = "文件后面有认不出的内容，摘要可能不完整"
			}
			break
		}
		// 每个属性的类型信息后面还有一个固定字节（UE 的 SaveGame 标记），值为 0。
		if _, ok := r.take(1); !ok {
			note = "文件后面有认不出的内容，摘要可能不完整"
			break
		}
		data, ok := r.take(int(size))
		if !ok {
			note = "文件后面有认不出的内容，摘要可能不完整"
			break
		}
		if n, keep := gvasNode(name, typ, extra, data); keep {
			root.Children = append(root.Children, n)
			root.Count++
		}
	}
	if root.Count == 0 && len(root.Children) == 0 {
		return Result{}, false
	}
	root.More = root.Count - len(root.Children)
	finishPreview(&root)
	return Result{Format: FormatGVAS, Root: &root, Note: note}, true
}

func shortClassName(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 && i+1 < len(name) {
		return name[i+1:]
	}
	return name
}

// gvasNode 把一个属性变成摘要节点。第二个返回值是 false 表示这个属性不放进摘要（缩略图之类）。
func gvasNode(name, typ, extra string, data []byte) (Node, bool) {
	n := Node{Name: name}
	switch typ {
	case "IntProperty":
		if len(data) >= 4 {
			n.Kind, n.Value = Scalar, strconv.FormatInt(int64(int32(binary.LittleEndian.Uint32(data))), 10)
		}
	case "Int64Property":
		if len(data) >= 8 {
			n.Kind, n.Value = Scalar, strconv.FormatInt(int64(binary.LittleEndian.Uint64(data)), 10)
		}
	case "Int8Property", "Int16Property", "UInt16Property", "UInt32Property", "UInt64Property":
		if v, ok := gvasInt(data); ok {
			n.Kind, n.Value = Scalar, strconv.FormatInt(v, 10)
		}
	case "FloatProperty":
		if len(data) >= 4 {
			n.Kind, n.Value = Scalar, strconv.FormatFloat(float64(math.Float32frombits(binary.LittleEndian.Uint32(data))), 'g', -1, 32)
		}
	case "DoubleProperty":
		if len(data) >= 8 {
			n.Kind, n.Value = Scalar, strconv.FormatFloat(math.Float64frombits(binary.LittleEndian.Uint64(data)), 'g', -1, 64)
		}
	case "BoolProperty":
		n.Kind, n.Value = Scalar, extra
	case "StrProperty", "NameProperty":
		rr := &gvasReader{data: data}
		if s, ok := rr.fstr(); ok {
			n.Kind, n.Value = Text, clip(s)
		}
	case "EnumProperty":
		rr := &gvasReader{data: data}
		if s, ok := rr.fstr(); ok {
			n.Kind, n.Value = Text, clip(s)
		}
	case "ByteProperty":
		if len(data) == 1 {
			n.Kind, n.Value = Scalar, strconv.Itoa(int(data[0]))
		} else {
			rr := &gvasReader{data: data}
			if s, ok := rr.fstr(); ok {
				n.Kind, n.Value = Text, clip(s)
			}
		}
	case "StructProperty":
		return gvasStruct(name, extra, data)
	case "ArrayProperty":
		if len(data) >= 4 {
			count := int(int32(binary.LittleEndian.Uint32(data)))
			if count < 0 {
				count = 0
			}
			if strings.EqualFold(extra, "ByteProperty") && count > 4096 {
				return Node{}, false // 缩略图、大块原始字节，不给摘要
			}
			n.Kind, n.Count, n.More = List, count, count
			if count > 0 && count <= 16 {
				// 小的标量数组把值读出来，AI 和人都能看懂。
				if vals := gvasArrayValues(extra, data[4:], count); len(vals) > 0 {
					n.Children = vals
					n.More = count - len(vals)
					finishPreview(&n)
				}
			}
		}
	case "SetProperty":
		if count, ok := gvasCount(data); ok {
			n.Kind, n.Count, n.More = List, count, count
		}
	case "MapProperty":
		if count, ok := gvasCount(data); ok {
			n.Kind, n.Value, n.Count, n.More = Object, "字典", count, count
		}
	default:
		return Node{}, false
	}
	if n.Kind == "" {
		return Node{}, false
	}
	return n, true
}

func gvasInt(data []byte) (int64, bool) {
	switch len(data) {
	case 1:
		return int64(int8(data[0])), true
	case 2:
		return int64(int16(binary.LittleEndian.Uint16(data))), true
	case 4:
		return int64(int32(binary.LittleEndian.Uint32(data))), true
	case 8:
		return int64(binary.LittleEndian.Uint64(data)), true
	}
	return 0, false
}

// gvasCount 给 Set/Map 的项数：数据开头常见是 int32 0 再跟真正的数量。
func gvasCount(data []byte) (int, bool) {
	if len(data) < 4 {
		return 0, false
	}
	a := int(int32(binary.LittleEndian.Uint32(data)))
	if a == 0 && len(data) >= 8 {
		b := int(int32(binary.LittleEndian.Uint32(data[4:])))
		if b >= 0 {
			return b, true
		}
	}
	if a < 0 {
		return 0, true
	}
	return a, true
}

// gvasStruct 处理常见结构：DateTime、Vector；别的只留结构名和大小。
func gvasStruct(name, structName string, data []byte) (Node, bool) {
	n := Node{Name: name}
	switch structName {
	case "DateTime":
		if len(data) >= 8 {
			ticks := int64(binary.LittleEndian.Uint64(data))
			// .NET ticks：从 0001-01-01 起的 100 纳秒；能落到合理年份就给人看得懂的日期。
			if ticks > 600000000000000000 && ticks < 1000000000000000000 {
				n.Kind, n.Value = Text, formatDotNetTicks(ticks)
				return n, true
			}
			n.Kind, n.Value = Text, strconv.FormatInt(ticks, 10)
			return n, true
		}
	case "Vector":
		if len(data) >= 12 {
			n.Kind = Text
			n.Value = fmt.Sprintf("(%.3g, %.3g, %.3g)",
				math.Float32frombits(binary.LittleEndian.Uint32(data)),
				math.Float32frombits(binary.LittleEndian.Uint32(data[4:])),
				math.Float32frombits(binary.LittleEndian.Uint32(data[8:])))
			return n, true
		}
	}
	n.Kind, n.Value = Text, fmt.Sprintf("%s（%d 字节）", structName, len(data))
	if structName == "" {
		n.Value = fmt.Sprintf("结构（%d 字节）", len(data))
	}
	return n, true
}

func formatDotNetTicks(ticks int64) string {
	// 0001-01-01 到 1970-01-01 的 ticks 差。
	const epoch = 621355968000000000
	if ticks <= epoch {
		return strconv.FormatInt(ticks, 10)
	}
	sec := (ticks - epoch) / 10000000
	nsec := (ticks - epoch) % 10000000 * 100
	return time.Unix(sec, nsec).UTC().Format("2006-01-02 15:04:05")
}

// gvasArrayValues 读小标量数组的前几项；读不动就不给子项。
func gvasArrayValues(inner string, data []byte, count int) []Node {
	var out []Node
	r := &gvasReader{data: data}
	for i := 0; i < count && i < 16; i++ {
		var n Node
		switch inner {
		case "IntProperty":
			v, ok := r.i32()
			if !ok {
				return out
			}
			n = Node{Kind: Scalar, Value: strconv.FormatInt(int64(v), 10)}
		case "FloatProperty":
			b, ok := r.take(4)
			if !ok {
				return out
			}
			n = Node{Kind: Scalar, Value: strconv.FormatFloat(float64(math.Float32frombits(binary.LittleEndian.Uint32(b))), 'g', -1, 32)}
		case "DoubleProperty":
			v, ok := r.u64()
			if !ok {
				return out
			}
			n = Node{Kind: Scalar, Value: strconv.FormatFloat(math.Float64frombits(v), 'g', -1, 64)}
		case "BoolProperty":
			b, ok := r.take(1)
			if !ok {
				return out
			}
			n = Node{Kind: Scalar, Value: strconv.FormatBool(b[0] != 0)}
		case "StrProperty", "NameProperty":
			s, ok := r.fstr()
			if !ok {
				return out
			}
			n = Node{Kind: Text, Value: clip(s)}
		default:
			return nil
		}
		out = append(out, n)
	}
	return out
}

// parsePacked 认压缩过的存档：常见的是前面带个 12 字节小头、从某个位置开始的 zlib 流（UE 存档，
// 解出来是 GVAS），也支持 gzip。只解开头一小段里能找到的压缩流，不认识的照样返回 false。
func parsePacked(data []byte) (Result, bool) {
	try := func(raw []byte) (Result, bool) {
		if res, ok := parseGVAS(raw); ok {
			return res, true
		}
		return Result{}, false
	}
	// gzip：1f 8b。
	if len(data) > 18 && data[0] == 0x1f && data[1] == 0x8b {
		if zr, err := gzip.NewReader(bytes.NewReader(data)); err == nil {
			out, err := io.ReadAll(io.LimitReader(zr, maxUnpacked+1))
			zr.Close()
			if err == nil && len(out) <= maxUnpacked {
				if res, ok := try(out); ok {
					return res, true
				}
			}
		}
	}
	// zlib：找开头 64 字节里像 zlib 头的位置。
	limit := len(data) - 2
	if limit > 64 {
		limit = 64
	}
	for i := 0; i < limit; i++ {
		if data[i] != 0x78 {
			continue
		}
		switch data[i+1] {
		case 0x01, 0x5e, 0x9c, 0xda:
		default:
			continue
		}
		zr, err := zlib.NewReader(bytes.NewReader(data[i:]))
		if err != nil {
			continue
		}
		out, err := io.ReadAll(io.LimitReader(zr, maxUnpacked+1))
		zr.Close()
		if err != nil && len(out) == 0 {
			continue
		}
		if len(out) > maxUnpacked {
			continue
		}
		if res, ok := try(out); ok {
			return res, true
		}
	}
	return Result{}, false
}
