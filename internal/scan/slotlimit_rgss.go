package scan

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxRGSSCriptBytes = 4 << 20
	maxRGSSTotalBytes = 32 << 20
)

// rgssScriptArchive 找 Data 目录下的脚本存档（XP .rxdata / VX .rvdata / VX Ace .rvdata2）。
// 只认 Data 里的标准明文文件；加密归档由 rgssArchiveSlotLimit 处理。
func rgssScriptArchive(installDir string) string {
	dataDir := filepath.Join(installDir, "Data")
	if !isDir(dataDir) {
		entries, err := os.ReadDir(installDir)
		if err != nil {
			return ""
		}
		dataDir = ""
		for _, e := range entries {
			if e.IsDir() && strings.EqualFold(e.Name(), "Data") {
				dataDir = filepath.Join(installDir, e.Name())
				break
			}
		}
		if dataDir == "" {
			return ""
		}
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return ""
	}
	for _, want := range []string{"Scripts.rvdata2", "Scripts.rvdata", "Scripts.rxdata"} {
		for _, e := range entries {
			if !e.IsDir() && strings.EqualFold(e.Name(), want) {
				return filepath.Join(dataDir, e.Name())
			}
		}
	}
	return ""
}

func rgssSlotLimit(archive string) int {
	src, err := readRGSSCripts(archive)
	if err != nil {
		return 0
	}
	return rgssSlotLimitFromSource(src)
}

func rgssArchiveSlotLimit(installDir string) int {
	data := readRGSSEncryptedScripts(installDir)
	if len(data) == 0 {
		return 0
	}
	src, err := readRGSSCriptsBytes(data)
	if err != nil {
		return 0
	}
	return rgssSlotLimitFromSource(src)
}

// readRGSSCripts 解析 Ruby Marshal 格式的脚本存档，把每段 zlib 压缩的脚本按顺序解出来。
func readRGSSCripts(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return readRGSSCriptsBytes(data)
}

func readRGSSCriptsBytes(data []byte) (string, error) {
	value, err := parseRubyMarshal(data)
	if err != nil {
		return "", err
	}
	entries, ok := value.([]any)
	if !ok {
		return "", errors.New("rgss: script archive is not an array")
	}
	var b strings.Builder
	for _, entry := range entries {
		parts, ok := entry.([]any)
		if !ok || len(parts) < 3 {
			continue
		}
		compressed, ok := parts[2].(string)
		if !ok || compressed == "" {
			continue
		}
		code, err := inflateRGSSCode([]byte(compressed))
		if err != nil {
			return "", err
		}
		if b.Len()+len(code) > maxRGSSTotalBytes {
			return "", errors.New("rgss: scripts too large")
		}
		b.WriteString(code)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func inflateRGSSCode(compressed []byte) (string, error) {
	zr, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return "", err
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, maxRGSSCriptBytes+1))
	if err != nil {
		return "", err
	}
	if len(out) > maxRGSSCriptBytes {
		return "", errors.New("rgss: script too large")
	}
	return string(out), nil
}

type rubyMarshal struct {
	data    []byte
	pos     int
	symbols []string
	objects []any
}

func parseRubyMarshal(data []byte) (any, error) {
	if len(data) < 2 || data[0] != 4 || data[1] != 8 {
		return nil, errors.New("ruby marshal: unsupported version")
	}
	m := &rubyMarshal{data: data, pos: 2}
	value, err := m.value()
	if err != nil {
		return nil, err
	}
	if m.pos != len(data) {
		return nil, fmt.Errorf("ruby marshal: %d trailing bytes", len(data)-m.pos)
	}
	return value, nil
}

func (m *rubyMarshal) byte() (byte, error) {
	if m.pos >= len(m.data) {
		return 0, io.ErrUnexpectedEOF
	}
	b := m.data[m.pos]
	m.pos++
	return b, nil
}

// readLong 按 Ruby Marshal 4.8 的变长整数格式读取。
func (m *rubyMarshal) readLong() (int, error) {
	b, err := m.byte()
	if err != nil {
		return 0, err
	}
	c := int8(b)
	if c == 0 {
		return 0, nil
	}
	if c > 4 {
		return int(c) - 5, nil
	}
	if c > 0 {
		var v uint64
		for i := 0; i < int(c); i++ {
			x, err := m.byte()
			if err != nil {
				return 0, err
			}
			v |= uint64(x) << (8 * uint(i))
		}
		return int(v), nil
	}
	if c < -4 {
		return int(c) + 5, nil
	}
	n := int(-c)
	if m.pos+n > len(m.data) {
		return 0, io.ErrUnexpectedEOF
	}
	var v uint64
	for i := 0; i < n; i++ {
		v |= uint64(m.data[m.pos+i]) << (8 * uint(i))
	}
	m.pos += n
	if n < 8 && v&(uint64(1)<<(8*uint(n)-1)) != 0 {
		v |= ^uint64(0) << (8 * uint(n))
	}
	return int(int64(v)), nil
}

func (m *rubyMarshal) value() (any, error) {
	t, err := m.byte()
	if err != nil {
		return nil, err
	}
	switch t {
	case '0':
		return nil, nil
	case 'T':
		return true, nil
	case 'F':
		return false, nil
	case 'i':
		return m.readLong()
	case ':':
		return m.symbol()
	case ';':
		idx, err := m.readLong()
		if err != nil {
			return nil, err
		}
		if idx < 0 || idx >= len(m.symbols) {
			return nil, fmt.Errorf("ruby marshal: bad symbol link %d", idx)
		}
		return m.symbols[idx], nil
	case '"':
		return m.str()
	case '[':
		return m.array()
	case '@':
		idx, err := m.readLong()
		if err != nil {
			return nil, err
		}
		if idx < 0 || idx >= len(m.objects) {
			return nil, fmt.Errorf("ruby marshal: bad object link %d", idx)
		}
		return m.objects[idx], nil
	case 'I':
		return m.ivar()
	default:
		return nil, fmt.Errorf("ruby marshal: unsupported type %q at %d", t, m.pos-1)
	}
}

func (m *rubyMarshal) symbol() (string, error) {
	n, err := m.readLong()
	if err != nil {
		return "", err
	}
	if n < 0 || m.pos+n > len(m.data) {
		return "", io.ErrUnexpectedEOF
	}
	symbol := string(m.data[m.pos : m.pos+n])
	m.pos += n
	m.symbols = append(m.symbols, symbol)
	return symbol, nil
}

func (m *rubyMarshal) str() (string, error) {
	n, err := m.readLong()
	if err != nil {
		return "", err
	}
	if n < 0 || m.pos+n > len(m.data) {
		return "", io.ErrUnexpectedEOF
	}
	s := string(m.data[m.pos : m.pos+n])
	m.pos += n
	m.objects = append(m.objects, s)
	return s, nil
}

func (m *rubyMarshal) array() ([]any, error) {
	n, err := m.readLong()
	if err != nil {
		return nil, err
	}
	if n < 0 || n > len(m.data)-m.pos {
		return nil, fmt.Errorf("ruby marshal: bad array length %d", n)
	}
	idx := len(m.objects)
	arr := make([]any, 0, n)
	m.objects = append(m.objects, arr)
	for i := 0; i < n; i++ {
		v, err := m.value()
		if err != nil {
			return nil, err
		}
		arr = append(arr, v)
	}
	m.objects[idx] = arr
	return arr, nil
}

func (m *rubyMarshal) ivar() (any, error) {
	v, err := m.value()
	if err != nil {
		return nil, err
	}
	n, err := m.readLong()
	if err != nil {
		return nil, err
	}
	if n < 0 || n > 1<<20 {
		return nil, fmt.Errorf("ruby marshal: bad ivar count %d", n)
	}
	for i := 0; i < n; i++ {
		if _, err := m.value(); err != nil {
			return nil, err
		}
		if _, err := m.value(); err != nil {
			return nil, err
		}
	}
	return v, nil
}

type rgssMethod struct {
	name string
	body string
}

var rgssMethodLine = regexp.MustCompile(`^([ \t]*)def[ \t]+(?:self\.|[A-Z][A-Za-z0-9_]*\.)?(savefile_max|create_savefile_windows|main)\b`)

var (
	rgssLiteralBody = regexp.MustCompile(`^\s*(?:return\s+)?(\d+)\s*;?\s*$`)
	rgssForRange    = regexp.MustCompile(`\bfor\s+\w+\s+in\s+0\s*(\.\.\.?)\s*(\d+)`)
	rgssEachRange   = regexp.MustCompile(`\(\s*0\s*(\.\.\.?)\s*(\d+)\s*\)\s*\.each`)
	rgssArrayNew    = regexp.MustCompile(`\bArray\s*\.\s*new\s*\(\s*(\d+)\s*\)`)
)

func rgssSlotLimitFromSource(src string) int {
	limit, matched := 0, false
	for _, method := range rgssMethods(stripRubyComments(src)) {
		switch method.name {
		case "savefile_max":
			n, ok := rgssLiteralInt(method.body)
			if !ok {
				return 0
			}
			limit, matched = n, true
		case "create_savefile_windows":
			if n, ok := rgssSaveWindowCount(method.body); ok {
				limit, matched = n, true
			}
		case "main":
			// XP 的 Scene_File#main 直接循环生成存档窗口；别的类的 main 不碰。
			if !strings.Contains(method.body, "Window_SaveFile") {
				continue
			}
			if n, ok := rgssSaveWindowCount(method.body); ok {
				limit, matched = n, true
			}
		}
	}
	if !matched || limit <= 0 {
		return 0
	}
	return limit
}

// rgssMethods 按脚本顺序找出关心的方法体。Ruby 标准脚本用缩进对齐 end，
// 这里按缩进找和 def 同级的 end，里面的 if/do 不会提前截断。
func rgssMethods(src string) []rgssMethod {
	lines := strings.Split(src, "\n")
	var out []rgssMethod
	for i := 0; i < len(lines); i++ {
		m := rgssMethodLine.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		indent := leadingIndentWidth(lines[i])
		j := i + 1
		for ; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "end" && leadingIndentWidth(lines[j]) <= indent {
				break
			}
		}
		if j >= len(lines) {
			break
		}
		out = append(out, rgssMethod{name: m[2], body: strings.Join(lines[i+1:j], "\n")})
		i = j
	}
	return out
}

func leadingIndentWidth(line string) int {
	n := 0
	for _, r := range line {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func rgssLiteralInt(body string) (int, bool) {
	m := rgssLiteralBody.FindStringSubmatch(strings.TrimSpace(body))
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func rgssSaveWindowCount(body string) (int, bool) {
	if m := rgssForRange.FindStringSubmatch(body); m != nil {
		return rgssRangeCount(m[1], m[2])
	}
	if m := rgssEachRange.FindStringSubmatch(body); m != nil {
		return rgssRangeCount(m[1], m[2])
	}
	if m := rgssArrayNew.FindStringSubmatch(body); m != nil {
		n, err := strconv.Atoi(m[1])
		if err == nil && n > 0 {
			return n, true
		}
	}
	return 0, false
}

func rgssRangeCount(dots, upper string) (int, bool) {
	n, err := strconv.Atoi(upper)
	if err != nil || n < 0 {
		return 0, false
	}
	if dots == "..." {
		if n <= 0 {
			return 0, false
		}
		return n, true
	}
	return n + 1, true
}

// stripRubyComments 去掉行注释和 =begin/=end 块注释，保留字符串里的 # 和换行。
func stripRubyComments(src string) string {
	lines := strings.Split(src, "\n")
	var b strings.Builder
	inBlock := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if inBlock {
			if strings.HasPrefix(trimmed, "=end") {
				inBlock = false
			}
		} else if strings.HasPrefix(trimmed, "=begin") {
			inBlock = true
		} else {
			b.WriteString(stripRubyLineComment(line))
		}
		if i < len(lines)-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func stripRubyLineComment(line string) string {
	var quote byte
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '#':
			return line[:i]
		}
	}
	return line
}
