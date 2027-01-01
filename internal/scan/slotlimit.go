package scan

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// SaveSlotLimit 尝试从游戏安装目录读出游戏内手动存档位上限；认不出返回 0。
// 支持 RPG Maker（MV/MZ 读核心脚本和插件、XP/VX/VX Ace 读 Data 里的脚本或加密归档、2000/2003 取固定值）、
// AI6WIN、NScripter、RAGE（GTA V / Red Dead Redemption 2）和《逸剑风云决》；
// Unity 走扩展表 unitySlotLimits，留给后续按游戏补充规则。
// 老存档库里可能还没记引擎标识，kind 为空时按安装目录补认。
func SaveSlotLimit(kind, installDir string) int {
	if installDir == "" {
		return 0
	}
	switch kind {
	case KindRPGMaker:
		return rpgMakerSlotLimit(installDir)
	case KindAI6Win:
		return ai6WinSlotLimit(installDir)
	case KindNScripter:
		return nscripterSlotLimit(installDir)
	case "rage":
		return rageSlotLimit(installDir)
	case "unreal":
		return unrealSlotLimit(installDir)
	case "unity":
		return unitySlotLimit(installDir)
	case "":
		if limit := ai6WinSlotLimit(installDir); limit > 0 {
			return limit
		}
		if limit := rageSlotLimit(installDir); limit > 0 {
			return limit
		}
		if limit := unrealSlotLimit(installDir); limit > 0 {
			return limit
		}
		if limit := unitySlotLimit(installDir); limit > 0 {
			return limit
		}
		if detectRPGMaker(installDir) != "" {
			return rpgMakerSlotLimit(installDir)
		}
		if limit := nscripterSlotLimit(installDir); limit > 0 {
			return limit
		}
	}
	return 0
}

const rpg2000SlotLimit = 15

func isRPG2000Install(installDir string) bool {
	return fileExists(filepath.Join(installDir, "RPG_RT.exe")) ||
		fileExists(filepath.Join(installDir, "RPG_RT.ini"))
}

func rpgMakerSlotLimit(installDir string) int {
	if bases := modernRPGMakerBases(installDir); len(bases) > 0 {
		return modernRPGMakerSlotLimit(bases)
	}
	if archive := rgssScriptArchive(installDir); archive != "" {
		return rgssSlotLimit(archive)
	}
	if limit := rgssArchiveSlotLimit(installDir); limit > 0 {
		return limit
	}
	if isRPG2000Install(installDir) {
		return rpg2000SlotLimit
	}
	return 0
}

func modernRPGMakerSlotLimit(bases []string) int {
	for _, base := range bases {
		jsDir := filepath.Join(base, "js")
		core := ""
		for _, name := range []string{"rpg_managers.js", "rmmz_managers.js"} {
			p := filepath.Join(jsDir, name)
			if fileExists(p) {
				core = p
				break
			}
		}
		if core == "" {
			continue
		}
		data, err := os.ReadFile(core)
		if err != nil || !bytes.Contains(data, []byte("maxSavefiles")) {
			continue
		}
		limit, matched, ok := maxSavefilesFromSource(string(data), nil, 0)
		if !matched || !ok || limit <= 0 {
			continue
		}
		plugins, ok := readRPGPlugins(jsDir)
		if !ok {
			return 0
		}
		for _, p := range plugins {
			if !p.Status || strings.TrimSpace(p.Name) == "" {
				continue
			}
			src, err := os.ReadFile(filepath.Join(jsDir, "plugins", p.Name+".js"))
			if err != nil || !bytes.Contains(src, []byte("maxSavefiles")) {
				continue
			}
			next, matched, ok := maxSavefilesFromSource(string(src), p.Parameters, limit)
			if !matched {
				continue
			}
			if !ok || next <= 0 {
				return 0
			}
			limit = next
		}
		return limit
	}
	return 0
}

type rpgPlugin struct {
	Name       string                     `json:"name"`
	Status     bool                       `json:"status"`
	Parameters map[string]json.RawMessage `json:"parameters"`
}

func readRPGPlugins(jsDir string) ([]rpgPlugin, bool) {
	data, err := os.ReadFile(filepath.Join(jsDir, "plugins.js"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, true
		}
		return nil, false
	}
	s := strings.TrimPrefix(string(data), "\ufeff")
	start := strings.IndexByte(s, '[')
	end := strings.LastIndexByte(s, ']')
	if start < 0 || end <= start {
		return nil, false
	}
	var plugins []rpgPlugin
	if json.Unmarshal([]byte(s[start:end+1]), &plugins) != nil {
		return nil, false
	}
	return plugins, true
}

var maxSavefilesAssign = regexp.MustCompile(`DataManager\s*\.\s*maxSavefiles\s*=`)

// maxSavefilesFromSource 从一段脚本里找 DataManager.maxSavefiles 的赋值，返回最后一个结果。
// matched 表示脚本里确实赋值了；ok=false 表示有赋值但认不出最终数值，此时不能拿旧值当准。
func maxSavefilesFromSource(src string, params map[string]json.RawMessage, current int) (int, bool, bool) {
	src = stripJSComments(src)
	matches := maxSavefilesAssign.FindAllStringIndex(src, -1)
	matched, okAll := false, true
	limit := current
	for _, m := range matches {
		if m[1] < len(src) && src[m[1]] == '=' {
			continue
		}
		matched = true
		rest := strings.TrimLeft(src[m[1]:], " \t\r\n")
		expr, ok := assignedReturnExpr(rest)
		if !ok {
			okAll = false
			continue
		}
		n, ok := evalMaxSavefilesExpr(expr, src, params, limit)
		if !ok || n <= 0 {
			okAll = false
			continue
		}
		limit = n
	}
	if !matched {
		return 0, false, false
	}
	if !okAll {
		return 0, true, false
	}
	return limit, true, true
}

func assignedReturnExpr(rest string) (string, bool) {
	if strings.HasPrefix(rest, "function") {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			return "", false
		}
		close := matchJSBrace(rest, open)
		if close < 0 {
			return "", false
		}
		return findReturnExpr(rest[open+1 : close])
	}
	arrow := strings.Index(rest, "=>")
	if arrow < 0 {
		return "", false
	}
	// 箭头函数之前的参数列表里不该出现语句结束符，避免把别处的箭头误当成这里的赋值。
	if strings.ContainsAny(rest[:arrow], ";\n") {
		return "", false
	}
	after := strings.TrimLeft(rest[arrow+2:], " \t\r\n")
	if strings.HasPrefix(after, "{") {
		close := matchJSBrace(after, 0)
		if close < 0 {
			return "", false
		}
		return findReturnExpr(after[1:close])
	}
	if i := strings.IndexAny(after, ";\n"); i >= 0 {
		after = after[:i]
	}
	after = strings.TrimSpace(after)
	return after, after != ""
}

var returnExprRe = regexp.MustCompile(`(?s)\breturn\s+([^;]+)`)

func findReturnExpr(body string) (string, bool) {
	m := returnExprRe.FindStringSubmatch(body)
	if m == nil {
		return "", false
	}
	expr := strings.TrimSpace(m[1])
	return expr, expr != ""
}

func matchJSBrace(s string, open int) int {
	depth := 0
	var quote byte
	for i := open; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'', '`':
			quote = c
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// stripJSComments 去掉行注释和块注释，保留字符串和换行，免得注释里的旧赋值被当成真的。
func stripJSComments(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	var quote byte
	lineComment, blockComment := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if lineComment {
			if c == '\n' {
				lineComment = false
				b.WriteByte(c)
			}
			continue
		}
		if blockComment {
			if c == '*' && i+1 < len(s) && s[i+1] == '/' {
				blockComment = false
				i++
			} else if c == '\n' {
				b.WriteByte(c)
			}
			continue
		}
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && i+1 < len(s) {
				i++
				b.WriteByte(s[i])
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			quote = c
			b.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(s) {
			if s[i+1] == '/' {
				lineComment = true
				i++
				continue
			}
			if s[i+1] == '*' {
				blockComment = true
				i++
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

var (
	ternaryRe     = regexp.MustCompile(`^([A-Za-z_$][\w$]*)\s*\?\s*([^:]+?)\s*:\s*(.+)$`)
	pathRe        = regexp.MustCompile(`^[A-Za-z_$][\w$]*(?:\s*\.\s*[A-Za-z_$][\w$]*)*$`)
	quotedRe      = regexp.MustCompile(`'([^']*)'|"([^"]*)"`)
	orDefaultRe   = regexp.MustCompile(`\|\|\s*(\d+)\b`)
	tailDefaultRe = regexp.MustCompile(`,\s*(\d+)\s*\)\s*$`)
)

func evalMaxSavefilesExpr(expr, src string, params map[string]json.RawMessage, current int) (int, bool) {
	expr = strings.TrimSpace(expr)
	if n, err := strconv.Atoi(expr); err == nil && n > 0 {
		return n, true
	}
	if m := ternaryRe.FindStringSubmatch(expr); m != nil {
		name, yes, no := m[1], strings.TrimSpace(m[2]), strings.TrimSpace(m[3])
		if yes == name {
			val, found := resolveJSValue(name, src, params)
			if !found {
				return 0, false
			}
			if val > 0 {
				return val, true
			}
			if strings.Contains(no, "_DataManager_maxSavefiles") || strings.Contains(no, "DataManager.maxSavefiles") {
				if current > 0 {
					return current, true
				}
				return 0, false
			}
			if n, ok := evalMaxSavefilesExpr(no, src, params, current); ok {
				return n, true
			}
		}
		return 0, false
	}
	if pathRe.MatchString(expr) {
		if val, ok := resolveJSValue(expr, src, params); ok {
			return val, true
		}
	}
	if n, ok := evalAssignedValue(expr, params); ok {
		return n, true
	}
	return 0, false
}

func resolveJSValue(expr, src string, params map[string]json.RawMessage) (int, bool) {
	expr = strings.TrimSpace(expr)
	if !pathRe.MatchString(expr) {
		return 0, false
	}
	if !strings.Contains(expr, ".") {
		var re *regexp.Regexp
		if strings.TrimSpace(src) != "" {
			re = regexp.MustCompile(`(?s)\b(?:var|let|const)\s+` + regexp.QuoteMeta(expr) + `\s*=\s*([^;]+);`)
		}
		if re != nil {
			all := re.FindAllStringSubmatch(src, -1)
			if len(all) > 0 {
				return evalAssignedValue(all[len(all)-1][1], params)
			}
		}
		re = regexp.MustCompile(`(?m)(?:^|[;\n])\s*` + regexp.QuoteMeta(expr) + `\s*=\s*([^;]+);`)
		all := re.FindAllStringSubmatch(src, -1)
		if len(all) > 0 {
			return evalAssignedValue(all[len(all)-1][1], params)
		}
		return 0, false
	}
	parts := strings.Split(expr, ".")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	pat := make([]string, len(parts))
	for i, p := range parts {
		pat[i] = regexp.QuoteMeta(p)
	}
	re := regexp.MustCompile(`(?m)(?:^|[;\n])\s*(?:(?:var|let|const)\s+)?` + strings.Join(pat, `\s*\.\s*`) + `\s*=\s*([^;]+);`)
	all := re.FindAllStringSubmatch(src, -1)
	if len(all) == 0 {
		return 0, false
	}
	return evalAssignedValue(all[len(all)-1][1], params)
}

// evalAssignedValue 解析插件里常见的上限表达式：纯数字、parameters['key'] || 默认值，
// 以及 getParamNumber(['KeyA', 'KeyB'], 默认值) 这种从插件参数取值的写法。
func evalAssignedValue(rhs string, params map[string]json.RawMessage) (int, bool) {
	rhs = strings.TrimSpace(rhs)
	if n, err := strconv.Atoi(rhs); err == nil && n >= 0 {
		return n, true
	}
	for _, m := range quotedRe.FindAllStringSubmatch(rhs, -1) {
		key := m[1]
		if key == "" {
			key = m[2]
		}
		raw, ok := params[key]
		if !ok {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) != nil {
			s = strings.Trim(string(raw), `"`)
		}
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n > 0 {
			return n, true
		}
	}
	if m := orDefaultRe.FindStringSubmatch(rhs); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n, true
		}
	}
	if m := tailDefaultRe.FindStringSubmatch(rhs); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n, true
		}
	}
	return 0, false
}
