package archive

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// PreviewFile 打开一份备份里的一个文件，只看开头一段，把里面能认出来的文字抽出来给人看。
// maxBytes 是最多读多少字节，maxChars 是最多返回多少个字；truncated 表示还有内容没展示完。
// 这里只读，不用来恢复；认不出文字时返回空串。
func PreviewFile(dir, name string, maxBytes int64, maxChars int) (text string, truncated bool, err error) {
	data, more, err := ReadFileHead(dir, name, maxBytes)
	if err != nil {
		return "", false, err
	}
	text, cut := readableText(data, maxChars)
	return text, more || cut, nil
}

// ReadFileHead 打开一份备份里的一个文件，只读开头 maxBytes 个字节。more 表示文件后面还有没读的。
// 只读，不用来恢复。文件不是普通文件时算作没有这个文件。
func ReadFileHead(dir, name string, maxBytes int64) (data []byte, more bool, err error) {
	rel, err := safeRel(name)
	if err != nil {
		return nil, false, err
	}
	p := filepath.Join(dir, filepath.FromSlash(rel))
	info, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		if _, dirErr := os.Stat(dir); dirErr == nil {
			return nil, false, ErrEntryNotFound
		}
		return nil, false, err
	}
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, ErrEntryNotFound
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	if maxBytes <= 0 {
		maxBytes = 64 << 10
	}
	data, err = io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > maxBytes {
		return data[:maxBytes], true, nil
	}
	return data, false, nil
}

// readableText 把一段字节里认得出的文字抽出来：连续的可打印字符算一串，控制字符当分隔。
// 一串里至少要有一个数字或字母两个字符才留下，免得满屏都是零碎的符号。
// 各串用换行分开；最多给 maxChars 个字，放不下时 truncated 为 true。
func readableText(data []byte, maxChars int) (string, bool) {
	if maxChars <= 0 {
		return "", false
	}
	text := decodeText(data)
	var runs []string
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		run := strings.Join(strings.Fields(b.String()), " ")
		b.Reset()
		if meaningful(run) {
			runs = append(runs, run)
		}
	}
	for _, r := range text {
		switch {
		case r == utf8.RuneError:
			// 认不出来的字节在按 UTF-8 看时也会变成这个字符，当分隔，别让它混进文字里。
			flush()
		case r == '\n' || r == '\r' || r == '\t':
			flush()
		case unicode.IsPrint(r):
			b.WriteRune(r)
		default:
			flush()
		}
	}
	flush()

	var out strings.Builder
	used := 0
	for i, run := range runs {
		if i > 0 {
			if used >= maxChars {
				return out.String(), true
			}
			out.WriteByte('\n')
			used++
		}
		if used >= maxChars {
			return out.String(), true
		}
		rs := []rune(run)
		left := maxChars - used
		if len(rs) > left {
			out.WriteString(string(rs[:left]))
			return out.String(), true
		}
		out.WriteString(run)
		used += len(rs)
	}
	return out.String(), false
}

// meaningful 判断一串里有没有像样的文字：至少两个字母或数字。
func meaningful(s string) bool {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
			if n >= 2 {
				return true
			}
		}
	}
	return false
}

// decodeText 猜文件的文字编码。带 BOM 的按 BOM 来；没 BOM 的，英文为主的 UTF-16 也认一下；
// 其余一律按 UTF-8 看，认不出来的字节会在 range 时变成替换字符，再被当成分隔。
func decodeText(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		return string(data[3:])
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		return decodeUTF16(data[2:], binary.LittleEndian)
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return decodeUTF16(data[2:], binary.BigEndian)
	case looksUTF16(data, binary.LittleEndian):
		return decodeUTF16(data, binary.LittleEndian)
	case looksUTF16(data, binary.BigEndian):
		return decodeUTF16(data, binary.BigEndian)
	default:
		return string(data)
	}
}

// looksUTF16 粗略判断是不是 UTF-16：前面一段里可读的英文字符码位要占一定比例。
// 纯中文的 UTF-16 文本没 BOM 时认不出来，会落回按 UTF-8 看；游戏存档里常见的是带英文的。
func looksUTF16(data []byte, order binary.ByteOrder) bool {
	n := len(data) / 2
	if n < 4 {
		return false
	}
	if n > 2048 {
		n = 2048
	}
	good := 0
	for i := 0; i < n; i++ {
		u := order.Uint16(data[2*i:])
		if u >= 0x20 && u <= 0x7E || u == '\n' || u == '\r' || u == '\t' {
			good++
		}
	}
	return good >= 4 && good*5 >= n
}

func decodeUTF16(data []byte, order binary.ByteOrder) string {
	n := len(data) / 2
	u := make([]uint16, n)
	for i := range u {
		u[i] = order.Uint16(data[2*i:])
	}
	return string(utf16.Decode(u))
}
