package scan

import (
	"errors"
	"strings"
)

var errVDF = errors.New("VDF 语法错误")

// parseVDF 解析 Valve 的 KeyValues 文本，比如 libraryfolders.vdf 和 appmanifest_*.acf。
// 嵌套的块用 / 拼进键名，所以 "AppState/name" 就能直接取到值。
func parseVDF(data []byte) (map[string]string, error) {
	out := map[string]string{}
	err := (&vdfParser{s: string(data)}).level(out, "")
	return out, err
}

type vdfParser struct {
	s string
	i int
}

const (
	tokString = iota
	tokOpen
	tokClose
	tokEOF
)

// level 解析一个块里的「键 值」和「键 { 子块 }」，直到右花括号或文件结束。
func (p *vdfParser) level(out map[string]string, prefix string) error {
	for {
		key, kind, err := p.next()
		if err != nil {
			return err
		}
		switch kind {
		case tokClose:
			return nil
		case tokEOF:
			if prefix == "" {
				return nil
			}
			return errVDF
		}
		value, kind, err := p.next()
		if err != nil {
			return err
		}
		switch kind {
		case tokOpen:
			if err := p.level(out, prefix+key+"/"); err != nil {
				return err
			}
		case tokString:
			out[prefix+key] = value
		default:
			return errVDF
		}
	}
}

// next 读下一个记号，跳过空白和两种注释。
func (p *vdfParser) next() (text string, kind int, err error) {
	for p.i < len(p.s) {
		switch c := p.s[p.i]; {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			p.i++
		case strings.HasPrefix(p.s[p.i:], "//"):
			if nl := strings.IndexByte(p.s[p.i:], '\n'); nl < 0 {
				p.i = len(p.s)
			} else {
				p.i += nl
			}
		case strings.HasPrefix(p.s[p.i:], "/*"):
			if end := strings.Index(p.s[p.i+2:], "*/"); end < 0 {
				p.i = len(p.s)
			} else {
				p.i += end + 4
			}
		case c == '{':
			p.i++
			return "", tokOpen, nil
		case c == '}':
			p.i++
			return "", tokClose, nil
		case c == '"':
			return p.quoted()
		default:
			return p.bare(), tokString, nil
		}
	}
	return "", tokEOF, nil
}

// quoted 读带引号的字符串。Steam 的转义规则：\n、\\、\" 是转义，
// 反斜杠后面跟别的字符时反斜杠原样保留，后面那个字符照常读。
func (p *vdfParser) quoted() (string, int, error) {
	p.i++
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch c {
		case '"':
			p.i++
			return b.String(), tokString, nil
		case '\\':
			if p.i+1 >= len(p.s) {
				return "", 0, errVDF
			}
			switch p.s[p.i+1] {
			case 'n':
				b.WriteByte('\n')
				p.i += 2
			case '\\', '"':
				b.WriteByte(p.s[p.i+1])
				p.i += 2
			default:
				b.WriteByte('\\')
				p.i++
			}
		default:
			b.WriteByte(c)
			p.i++
		}
	}
	return "", 0, errVDF
}

// bare 读不带引号的字符串，到空白、引号或花括号为止。
func (p *vdfParser) bare() string {
	start := p.i
	for p.i < len(p.s) && !strings.ContainsRune(" \t\r\n\"{}", rune(p.s[p.i])) {
		p.i++
	}
	return p.s[start:p.i]
}
