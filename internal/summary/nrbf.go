package summary

import (
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// 记录类型的编号，见 [MS-NRBF] 2.1.2.1（.NET 的二进制序列化格式）。
const (
	recClassWithId    = 1 // 类在前面登记过：只有对象编号和类的编号
	recSystemClass    = 2 // 只有字段名、没有类型：得有程序集才知道怎么读
	recClass          = 3
	recClassTypes     = 4 // 带字段类型
	recClassTypesLib  = 5 // 带字段类型和所在的库
	recString         = 6
	recArray          = 7 // 多维、交错或带下界的数组
	recTypedPrimitive = 8 // 装在 Object 里的基本值：带一个类型编号
	recRef            = 9
	recNull           = 10
	recEnd            = 11
	recLibrary        = 12
	recNull256        = 13
	recNullMultiple   = 14
	recArrayPrimitive = 15 // 一维的基本类型数组
	recArrayObject    = 16
	recArrayString    = 17
)

// 成员的类型（BinaryTypeEnum）。
const (
	btPrimitive byte = iota
	btString
	btObject
	btSystemClass
	btClass
	btObjectArray
	btStringArray
	btPrimitiveArray
)

// 基本类型的编号（PrimitiveTypeEnumeration）。
const (
	ptBool byte = iota + 1
	ptByte
	ptSByte
	ptChar
	ptInt16
	ptUInt16
	ptInt32
	ptUInt32
	ptInt64
	ptUInt64
	ptSingle
	ptDouble
	ptDecimal
	ptDateTime
	ptTimeSpan
)

const (
	headerSize    = 17                                     // 文件头的长度
	maxArrayItems = 200                                    // 一个数组最多留下多少项给摘要看，其余只读过去
	maxArrayTotal = 1 << 24                                // 元素总数的上限，防的是读坏了的数据
	dotnetEpoch   = 62_135_596_800_000_000                 // 0001-01-01 到 1970-01-01 的 ticks
	nanosMax      = int64(9_000_000_000_000_000_000) / 100 // 换算成纳秒不溢出的最大 ticks
)

var (
	errEnd = errors.New("读到了结尾")
	errBad = errors.New("认不出的内容")
)

// primitiveBytes 是定长基本类型各占几个字节；0 表示这里不会读（小数是按字符串存的）。
func primitiveBytes(t byte) int {
	switch t {
	case ptBool, ptByte, ptSByte:
		return 1
	case ptChar, ptInt16, ptUInt16:
		return 2
	case ptInt32, ptUInt32, ptSingle:
		return 4
	case ptInt64, ptUInt64, ptDouble, ptDateTime, ptTimeSpan:
		return 8
	}
	return 0
}

// nval 是读出来的一个值。
type nval struct {
	kind   byte // r 引用、s 字符串、c 标量、o 对象、l 列表
	ref    int32
	text   string
	scalar string
	class  string
	fields []nfield
	items  []*nval
	count  int // 列表的总项数，items 可能只是开头一部分
}

type nfield struct {
	name string
	v    *nval
}

// classMeta 是一个类的字段表：名字、类型和附加信息。同一个类的对象会反复用到它。
type classMeta struct {
	name  string
	names []string
	types []byte // 空的是只带字段名的写法，值读不了
	infos []any  // Primitive 和 PrimitiveArray 是 byte，SystemClass 和 Class 是 string，其余 nil
}

var nullVal = &nval{kind: 'c', scalar: "null"}

type nrbfReader struct {
	data []byte
	pos  int
	objs map[int32]*nval // 编号可以是负的：Unity 自带的实现给内部对象发负编号
	meta map[int32]*classMeta
	root *nval
	err  error
	// Unity 自带的老实现和规范有三处不一样（见 info、arrayBody 和 primitive 的小数），读的时候按哪一套。
	mono bool
}

// parseNRBF 把 data 当 BinaryFormatter 的输出读成摘要。认不出返回 false。
//
// 这种文件有两套写法：规范（微软 .NET 的实现）和 Unity 自带的老实现，差别见 nrbfReader 的 mono。
// 不去猜是哪一套：两套各读一遍，取能完整读到文件末尾的那个；都读不完就取读得远的。
func parseNRBF(data []byte) (Result, bool) {
	// 文件头：记录类型 0，最上面那个对象的编号，-1，主版本号 1。
	if len(data) < headerSize || data[0] != 0 || binary.LittleEndian.Uint32(data[9:13]) != 1 {
		return Result{}, false
	}
	var best *nrbfReader
	for _, mono := range []bool{false, true} {
		r := readNRBF(data, mono)
		if r.root == nil {
			continue
		}
		if best == nil || r.complete() || !best.complete() && r.pos > best.pos {
			best = r
		}
		if best.complete() {
			break
		}
	}
	if best == nil {
		return Result{}, false
	}
	c := &converter{objs: best.objs, visiting: map[int32]bool{}, budget: MaxNodes}
	root := c.node("", best.root, 0)
	res := Result{Format: FormatNRBF, Root: &root}
	if !best.complete() {
		res.Note = "文件后面的内容认不出，摘要可能不完整"
	}
	return res, true
}

// readNRBF 从文件头后面开始把整个流读一遍：先读最上面那个对象，再把后面被引用的对象读完。
func readNRBF(data []byte, mono bool) *nrbfReader {
	r := &nrbfReader{data: data, pos: headerSize, objs: map[int32]*nval{}, meta: map[int32]*classMeta{}, mono: mono}
	for r.root == nil && r.err == nil {
		for _, v := range r.values() {
			if v != nil {
				r.root = v
				break
			}
		}
	}
	for r.err == nil {
		r.values()
	}
	return r
}

func (r *nrbfReader) complete() bool {
	return r.err == errEnd && r.pos == len(r.data)
}

func (r *nrbfReader) fail() {
	if r.err == nil {
		r.err = errBad
	}
}

// take 取下面 n 个字节。不够就把错记下，以后每次都返回空。
func (r *nrbfReader) take(n int) []byte {
	if r.err != nil || n < 0 || n > len(r.data)-r.pos {
		r.fail()
		return nil
	}
	b := r.data[r.pos : r.pos+n]
	r.pos += n
	return b
}

func (r *nrbfReader) u8() byte {
	b := r.take(1)
	if b == nil {
		return 0
	}
	return b[0]
}

func (r *nrbfReader) u16() uint16 {
	b := r.take(2)
	if b == nil {
		return 0
	}
	return binary.LittleEndian.Uint16(b)
}

func (r *nrbfReader) u32() uint32 {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return binary.LittleEndian.Uint32(b)
}

func (r *nrbfReader) i32() int32 { return int32(r.u32()) }

func (r *nrbfReader) u64() uint64 {
	b := r.take(8)
	if b == nil {
		return 0
	}
	return binary.LittleEndian.Uint64(b)
}

func (r *nrbfReader) i64() int64 { return int64(r.u64()) }

// str 读一个字符串：长度用 7 位一组变长编码写在前面。
func (r *nrbfReader) str() string {
	n, shift := 0, uint(0)
	for {
		b := r.u8()
		if r.err != nil {
			return ""
		}
		n |= int(b&0x7f) << shift
		if b&0x80 == 0 {
			break
		}
		shift += 7
		if shift > 28 {
			r.fail()
			return ""
		}
	}
	raw := r.take(n)
	if r.err != nil {
		return ""
	}
	if !utf8.Valid(raw) {
		r.fail()
		return ""
	}
	return string(raw)
}

// values 读下一个记录，返回它代表的值。一条「多个 null」的记录顶好几个值，所以是切片。
func (r *nrbfReader) values() []*nval {
	tag := r.u8()
	if r.err != nil {
		return nil
	}
	switch tag {
	case recLibrary:
		r.i32()
		r.str() // 库名对摘要没用，读过去就行
		return r.values()
	case recClassWithId:
		id := r.i32()
		m := r.meta[r.i32()]
		if r.err != nil {
			return nil
		}
		if m == nil {
			r.fail()
			return nil
		}
		return []*nval{r.readObject(id, m)}
	case recClassTypes, recClassTypesLib, recSystemClass, recClass:
		id, m := r.readClassMeta(tag)
		if r.err != nil {
			return nil
		}
		return []*nval{r.readObject(id, m)}
	case recString:
		id := r.i32()
		v := &nval{kind: 's', text: r.str()}
		if r.err != nil {
			return nil
		}
		r.objs[id] = v
		return []*nval{v}
	case recTypedPrimitive:
		return []*nval{r.primitive(r.u8())}
	case recRef:
		id := r.i32()
		if r.err != nil {
			return nil
		}
		return []*nval{{kind: 'r', ref: id}}
	case recNull:
		return []*nval{nullVal}
	case recNullMultiple:
		return r.nulls(int(r.i32()))
	case recNull256:
		return r.nulls(int(r.u8()))
	case recArray:
		return []*nval{r.readArray()}
	case recArrayPrimitive:
		return []*nval{r.readPrimitiveArray()}
	case recArrayObject, recArrayString:
		return []*nval{r.readObjectArray()}
	case recEnd:
		r.err = errEnd
		return nil
	}
	r.fail()
	return nil
}

func (r *nrbfReader) nulls(n int) []*nval {
	if r.err != nil || n < 0 || n > 1<<16 {
		r.fail()
		return nil
	}
	out := make([]*nval, n)
	for i := range out {
		out[i] = nullVal
	}
	return out
}

// readClassMeta 读一个类的字段表，记进 meta。只带字段名的写法读出来 types 是空的。
func (r *nrbfReader) readClassMeta(tag byte) (int32, *classMeta) {
	id := r.i32()
	m := &classMeta{name: r.str()}
	n := int(r.i32())
	if r.err != nil || n < 0 || n > 1<<16 {
		r.fail()
		return 0, nil
	}
	m.names = make([]string, n)
	for i := range m.names {
		m.names[i] = r.str()
	}
	if r.err != nil {
		return 0, nil
	}
	r.meta[id] = m
	if tag == recSystemClass || tag == recClass {
		return id, m
	}
	m.types = make([]byte, n)
	for i := range m.types {
		m.types[i] = r.u8()
	}
	m.infos = make([]any, n)
	for i, bt := range m.types {
		if bt > btPrimitiveArray {
			r.fail()
			return 0, nil
		}
		m.infos[i] = r.info(bt)
	}
	if tag == recClassTypesLib {
		r.i32() // 所属库的编号
	}
	if r.err != nil {
		return 0, nil
	}
	return id, m
}

// info 读成员类型的附加信息：基本类型是类型编号，系统类是类名，其余没有。
// 自定义类是类名，Unity 自带的老实现在后面还多写一个所属库的编号。
func (r *nrbfReader) info(bt byte) any {
	switch bt {
	case btPrimitive, btPrimitiveArray:
		return r.u8()
	case btSystemClass, btClass:
		name := r.str()
		if bt == btClass && r.mono {
			r.i32()
		}
		return name
	}
	return nil
}

// readObject 按 m 的字段表读一个对象的各个字段值。
func (r *nrbfReader) readObject(id int32, m *classMeta) *nval {
	o := &nval{kind: 'o', class: m.name}
	r.objs[id] = o // 先登记，字段里引用自己也能找到
	if m.types == nil {
		// 类只写了字段名、没写类型：值读不了，字段名列出来，值记成没读到。
		for _, name := range m.names {
			o.fields = append(o.fields, nfield{name: name})
		}
		r.fail()
		return o
	}
	for i := 0; i < len(m.names) && r.err == nil; i++ {
		vs := r.member(m.types[i], m.infos[i])
		for j, v := range vs {
			o.fields = append(o.fields, nfield{name: m.names[min(i+j, len(m.names)-1)], v: v})
		}
		if len(vs) > 1 {
			i += len(vs) - 1 // 一条「多个 null」的记录顶好几个成员
		}
	}
	return o
}

// member 读一个成员的值：声明成基本类型的直接就是值，其余的带自己的记录头。
func (r *nrbfReader) member(bt byte, info any) []*nval {
	if bt == btPrimitive {
		return []*nval{r.primitive(info.(byte))}
	}
	return r.values()
}

// primitive 按类型编号读一个基本类型的值，直接格式化成给人看的文字。
func (r *nrbfReader) primitive(t byte) *nval {
	if r.err != nil {
		return nullVal
	}
	scalar := func(s string) *nval { return &nval{kind: 'c', scalar: s} }
	switch t {
	case ptBool:
		return scalar(strconv.FormatBool(r.u8() != 0))
	case ptByte:
		return scalar(strconv.FormatUint(uint64(r.u8()), 10))
	case ptSByte:
		return scalar(strconv.FormatInt(int64(int8(r.u8())), 10))
	case ptChar:
		return &nval{kind: 's', text: string(rune(r.u16()))}
	case ptInt16:
		return scalar(strconv.FormatInt(int64(int16(r.u16())), 10))
	case ptUInt16:
		return scalar(strconv.FormatUint(uint64(r.u16()), 10))
	case ptInt32:
		return scalar(strconv.FormatInt(int64(r.i32()), 10))
	case ptUInt32:
		return scalar(strconv.FormatUint(uint64(r.u32()), 10))
	case ptInt64:
		return scalar(strconv.FormatInt(r.i64(), 10))
	case ptUInt64:
		return scalar(strconv.FormatUint(r.u64(), 10))
	case ptSingle:
		return scalar(strconv.FormatFloat(float64(math.Float32frombits(r.u32())), 'g', -1, 32))
	case ptDouble:
		return scalar(strconv.FormatFloat(math.Float64frombits(r.u64()), 'g', -1, 64))
	case ptDecimal:
		// 规范里小数按字符串写（"12.5"）；Unity 自带的老实现写的是 8 个字节的数。
		if s, ok := r.decimalString(); ok {
			return scalar(s)
		}
		return scalar(strconv.FormatInt(r.i64(), 10))
	case ptDateTime:
		ticks := r.i64()
		if r.err != nil || ticks <= 0 || ticks-dotnetEpoch > nanosMax {
			return scalar(strconv.FormatInt(ticks, 10))
		}
		return scalar(time.Unix(0, (ticks-dotnetEpoch)*100).Format("2006-01-02 15:04:05"))
	case ptTimeSpan:
		ticks := r.i64()
		if r.err != nil || ticks > nanosMax || ticks < -nanosMax {
			return scalar(strconv.FormatInt(ticks, 10))
		}
		return scalar(time.Duration(ticks * 100).String())
	}
	r.fail()
	return nullVal
}

// decimalString 看 Decimal 是不是按字符串写的：长度后面跟着一串数字。是就读掉并返回。
func (r *nrbfReader) decimalString() (string, bool) {
	n, width := 0, 0
	for shift := uint(0); ; shift += 7 {
		if r.pos+width >= len(r.data) || shift > 21 {
			return "", false
		}
		b := r.data[r.pos+width]
		width++
		n |= int(b&0x7f) << shift
		if b&0x80 == 0 {
			break
		}
	}
	if n == 0 || n > 64 || r.pos+width+n > len(r.data) {
		return "", false
	}
	s := r.data[r.pos+width : r.pos+width+n]
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c == '.' || c == ',' || c == '-' || c == '+') {
			return "", false
		}
	}
	r.take(width + n)
	return string(s), true
}

// primitives 连着读 n 个同一种基本类型的值。只留开头的一部分给摘要看，其余读过去。
func (r *nrbfReader) primitives(id int32, n int, t byte) *nval {
	size := primitiveBytes(t)
	if r.err != nil || size == 0 || n < 0 || n > maxArrayTotal || int64(n)*int64(size) > int64(len(r.data)-r.pos) {
		r.fail()
		return nil
	}
	l := &nval{kind: 'l', count: n}
	r.objs[id] = l
	keep := min(n, maxArrayItems)
	for range keep {
		l.items = append(l.items, r.primitive(t))
	}
	r.take((n - keep) * size)
	return l
}

// readPrimitiveArray 读 ArraySinglePrimitive：编号、个数、元素类型，然后是值。
func (r *nrbfReader) readPrimitiveArray() *nval {
	id, n, t := r.i32(), int(r.i32()), r.u8()
	if r.err != nil {
		return nil
	}
	return r.primitives(id, n, t)
}

// readArray 读 BinaryArray：可能多维、可能带下界，摘要里一律当一维列表。
func (r *nrbfReader) readArray() *nval {
	id := r.i32()
	shape := r.u8() // 0 一维、1 交错、2 多维；3 到 5 是各自带下界的写法
	if r.err != nil || shape > 5 {
		r.fail()
		return nil
	}
	rank := 1
	if shape == 2 || shape == 5 || r.mono {
		rank = int(r.i32()) // 规范里只有多维的才写维数；Unity 自带的老实现都写
	}
	return r.arrayBody(id, shape, rank)
}

// arrayBody 读维数后面的部分：各维长度、（下界、）元素类型，然后是元素。
func (r *nrbfReader) arrayBody(id int32, shape byte, rank int) *nval {
	if r.err != nil || rank < 1 || rank > 32 {
		r.fail()
		return nil
	}
	total := 1
	for range rank {
		n := int(r.i32())
		if r.err != nil || n < 0 || int64(total)*int64(n) > maxArrayTotal {
			r.fail()
			return nil
		}
		total *= n
	}
	if shape >= 3 {
		for range rank {
			r.i32() // 下界对摘要没用
		}
	}
	bt := r.u8()
	if bt > btPrimitiveArray {
		r.fail()
		return nil
	}
	info := r.info(bt)
	if r.err != nil {
		return nil
	}
	if bt == btPrimitiveArray {
		return r.primitives(id, total, info.(byte))
	}
	return r.recordArray(id, total)
}

// readObjectArray 读 ArraySingleObject 和 ArraySingleString：每一项都是一条记录。
func (r *nrbfReader) readObjectArray() *nval {
	id := r.i32()
	n := int(r.i32())
	if r.err != nil || n < 0 || n > maxArrayTotal {
		r.fail()
		return nil
	}
	return r.recordArray(id, n)
}

// recordArray 读一个每一项都是记录的数组。
func (r *nrbfReader) recordArray(id int32, n int) *nval {
	l := &nval{kind: 'l', count: n}
	r.objs[id] = l
	for done := 0; done < n && r.err == nil; {
		vs := r.values()
		if len(vs) == 0 {
			if r.err == nil {
				r.fail()
			}
			break
		}
		for _, v := range vs {
			if done < maxArrayItems {
				l.items = append(l.items, v)
			}
			done++
		}
	}
	return l
}

// ---- 把读出来的值变成摘要树 ----

type converter struct {
	objs     map[int32]*nval
	visiting map[int32]bool // 正在顺着引用展开的对象，防互相引用绕不出来
	budget   int
}

func (c *converter) node(name string, v *nval, depth int) Node {
	if v == nil {
		return Node{Name: name, Kind: Scalar, Value: "（没读到）"}
	}
	switch v.kind {
	case 'r':
		t := c.objs[v.ref]
		if t == nil || c.visiting[v.ref] {
			return Node{Name: name, Kind: Scalar, Value: "（引用）"}
		}
		c.visiting[v.ref] = true
		n := c.node(name, t, depth)
		delete(c.visiting, v.ref)
		return n
	case 's':
		return Node{Name: name, Kind: Text, Value: clip(v.text)}
	case 'c':
		return Node{Name: name, Kind: Scalar, Value: v.scalar}
	case 'l':
		return c.list(name, v.items, v.count, depth)
	}
	// 对象：几种常见的集合按它们本来的样子给，别把内部的字段倒出来。
	if items, count, ok := c.asList(v); ok {
		return c.list(name, items, count, depth)
	}
	if fields, ok := c.asDictionary(v); ok {
		return c.object(name, "字典", fields, depth)
	}
	return c.object(name, shortName(v.class), v.fields, depth)
}

// deref 顺着引用走一步；引用的对象没读到时返回 nil。
func (c *converter) deref(v *nval) *nval {
	if v != nil && v.kind == 'r' {
		return c.objs[v.ref]
	}
	return v
}

func (c *converter) field(v *nval, name string) *nval {
	for _, f := range v.fields {
		if f.name == name {
			return c.deref(f.v)
		}
	}
	return nil
}

// asList 认 List<T>：真正的项在 _items 里，有效的只有前 _size 个。
func (c *converter) asList(v *nval) ([]*nval, int, bool) {
	if !strings.HasPrefix(v.class, "System.Collections.Generic.List`1") {
		return nil, 0, false
	}
	items := c.field(v, "_items")
	size := c.field(v, "_size")
	if items == nil || items.kind != 'l' || size == nil || size.kind != 'c' {
		return nil, 0, false
	}
	n, err := strconv.Atoi(size.scalar)
	if err != nil || n < 0 || n > len(items.items) {
		return nil, 0, false
	}
	return items.items, n, true
}

// asDictionary 认 Hashtable 和 Dictionary<K,V>：它们存的是一对对的键值，拼回「键 → 值」。
func (c *converter) asDictionary(v *nval) ([]nfield, bool) {
	if strings.Contains(v.class, "Hashtable") {
		keys := c.field(v, "Keys")
		values := c.field(v, "Values")
		if keys == nil || values == nil || keys.kind != 'l' || values.kind != 'l' {
			return nil, false
		}
		n := min(len(keys.items), len(values.items))
		fields := make([]nfield, n)
		for i := range n {
			fields[i] = nfield{name: c.keyLabel(keys.items[i], i), v: values.items[i]}
		}
		return fields, true
	}
	if strings.Contains(v.class, "Dictionary`2") {
		pairs := c.field(v, "KeyValuePairs")
		if pairs == nil || pairs.kind != 'l' {
			return nil, false
		}
		var fields []nfield
		for i, p := range pairs.items {
			p = c.deref(p)
			if p == nil || p.kind != 'o' {
				continue
			}
			key, value := c.field(p, "key"), c.field(p, "value")
			if key == nil || value == nil {
				continue
			}
			fields = append(fields, nfield{name: c.keyLabel(key, i), v: value})
		}
		return fields, true
	}
	return nil, false
}

// keyLabel 把字典的键变成字段名：字符串和数字直接用，其余的按序号。
func (c *converter) keyLabel(v *nval, i int) string {
	v = c.deref(v)
	switch {
	case v == nil:
	case v.kind == 's':
		return clip(v.text)
	case v.kind == 'c':
		return v.scalar
	}
	return "第 " + strconv.Itoa(i+1) + " 项"
}

func (c *converter) list(name string, items []*nval, count int, depth int) Node {
	if depth > MaxDepth || c.budget <= 0 {
		return Node{Name: name, Kind: List, Count: count, More: count, Value: "…"}
	}
	c.budget--
	n := Node{Name: name, Kind: List, Count: count}
	for i, it := range items {
		if i >= count || len(n.Children) >= MaxChildren || c.budget <= 0 {
			break
		}
		n.Children = append(n.Children, c.node("", it, depth+1))
	}
	n.More = n.Count - len(n.Children)
	finishPreview(&n)
	return n
}

func (c *converter) object(name, label string, fields []nfield, depth int) Node {
	if depth > MaxDepth || c.budget <= 0 {
		return Node{Name: name, Kind: Object, Value: label, Count: len(fields), More: len(fields)}
	}
	c.budget--
	n := Node{Name: name, Kind: Object, Value: label, Count: len(fields)}
	for _, f := range fields {
		if len(n.Children) >= MaxChildren || c.budget <= 0 {
			break
		}
		n.Children = append(n.Children, c.node(f.name, f.v, depth+1))
	}
	n.More = n.Count - len(n.Children)
	finishPreview(&n)
	return n
}

// shortName 把类名缩短给人看：去掉命名空间，泛型参数只留类型名。
// System.Collections.Generic.List`1[[System.Int32, mscorlib, Version=4.0.0.0]] → List<int>
func shortName(full string) string {
	name := full
	var args []string
	if i := strings.Index(full, "[["); i >= 0 && strings.HasSuffix(full, "]]") {
		name = full[:i]
		for _, a := range strings.Split(full[i+2:len(full)-2], "],[") {
			if j := strings.Index(a, ","); j >= 0 {
				a = a[:j] // 逗号后面是所在的库
			}
			args = append(args, typeName(a))
		}
	}
	if j := strings.Index(name, "`"); j >= 0 {
		name = name[:j]
	}
	name = lastSegment(name)
	if len(args) == 0 {
		return name
	}
	return name + "<" + strings.Join(args, ", ") + ">"
}

func typeName(full string) string {
	if alias, ok := typeAliases[lastSegment(full)]; ok {
		return alias
	}
	return shortName(full)
}

// typeAliases 是 .NET 基本类型的惯用叫法。
var typeAliases = map[string]string{
	"Boolean": "bool", "Byte": "byte", "SByte": "sbyte", "Char": "char", "Int16": "short",
	"UInt16": "ushort", "Int32": "int", "UInt32": "uint", "Int64": "long", "UInt64": "ulong",
	"Single": "float", "Double": "double", "Decimal": "decimal", "String": "string", "Object": "object",
}

func lastSegment(s string) string {
	if i := strings.LastIndex(s, "."); i >= 0 {
		return s[i+1:]
	}
	return s
}
