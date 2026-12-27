package summary

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Brief 是「概况」里露出来的一个顶层字段：默认只看这么几项，想看全了再点「全部内容」。
type Brief struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`            // scalar、text、list、object
	Value string `json:"value,omitempty"` // scalar、text：给人看的值，小数会修短
	Count int    `json:"count,omitempty"` // list、object：项数
}

// briefLimit 是概况最多列几项：多了就又变回一屏了。
const briefLimit = 6

type briefRule struct {
	key   string
	group int // 越小越像「打到什么程度了」
}

// briefRules 按组从「最像进度」到「资源属性」排。只看字段名，不知道每款游戏怎么存，
// 所以这只是猜；界面上会说清楚，挑不出就老实说挑不出。
var briefRules = []briefRule{
	{"progress", 0}, {"completion", 0}, {"percent", 0}, {"进度", 0},
	{"chapter", 1}, {"stage", 1}, {"phase", 1}, {"episode", 1}, {"round", 1}, {"wave", 1}, {"act", 1},
	{"level", 1}, {"levels", 1}, {"lv", 1}, {"rank", 1}, {"tier", 1}, {"等级", 1}, {"级别", 1}, {"章节", 1}, {"关卡", 1}, {"阶段", 1},
	{"money", 2}, {"gold", 2}, {"coin", 2}, {"coins", 2}, {"cash", 2}, {"gem", 2}, {"gems", 2}, {"diamond", 2},
	{"score", 2}, {"point", 2}, {"points", 2}, {"金币", 2}, {"金钱", 2}, {"积分", 2}, {"分数", 2},
	{"day", 3}, {"days", 3}, {"playtime", 3}, {"date", 3}, {"year", 3}, {"hour", 3}, {"duration", 3}, {"time", 3},
	{"map", 3}, {"maps", 3}, {"scene", 3}, {"location", 3}, {"area", 3}, {"zone", 3}, {"place", 3},
	{"天数", 3}, {"游戏时间", 3}, {"时长", 3}, {"日期", 3}, {"年份", 3},
	{"quest", 4}, {"quests", 4}, {"mission", 4}, {"missions", 4}, {"task", 4}, {"tasks", 4}, {"story", 4}, {"stories", 4},
	{"clear", 4}, {"complete", 4}, {"finish", 4}, {"unlock", 4}, {"achiev", 4}, {"任务", 4}, {"剧情", 4}, {"通关", 4}, {"完成", 4}, {"解锁", 4}, {"成就", 4},
	{"exp", 5}, {"experience", 5}, {"stamina", 5}, {"energy", 5}, {"hp", 5}, {"health", 5}, {"power", 5}, {"strength", 5},
	{"skill", 5}, {"skills", 5}, {"reputation", 5}, {"fame", 5}, {"经验", 5}, {"体力", 5}, {"耐力", 5}, {"技能", 5}, {"声望", 5},
}

// technicalTokens 是字段名里的技术性词：ID、哈希、版本号这些不是给人看的进度。
var technicalTokens = map[string]bool{
	"id": true, "guid": true, "uuid": true, "hash": true, "ticks": true, "version": true, "ver": true,
	"seed": true, "index": true, "idx": true, "slot": true, "key": true, "token": true, "checksum": true, "crc": true,
	"jsonobject": true, "jobject": true,
}

// fieldInfo 是挑概况用的一个顶层字段，和展示用的 Node 分开：
// JSON 顶层特别大时展示的树只留前 MaxChildren 个，挑概况得看全，不然像 level 这种字段在后面就漏了。
type fieldInfo struct {
	Name  string
	Kind  string
	Value string
	Count int
}

// rootFields 把展示树里列出来的顶层字段转成挑概况用的样子。
func rootFields(root *Node) []fieldInfo {
	if root == nil || root.Kind != Object {
		return nil
	}
	out := make([]fieldInfo, 0, len(root.Children))
	for _, c := range root.Children {
		out = append(out, fieldInfo{Name: c.Name, Kind: c.Kind, Value: c.Value, Count: c.Count})
	}
	return out
}

// pickBrief 从顶层字段里挑出概况要露的那几项，并返回没露出来的顶层字段数（total 是顶层字段总数）。
// 非零的值排前面（零值多半是还没到/还没开），同档里按字段原来的先后。
func pickBrief(fields []fieldInfo, total int) ([]Brief, int) {
	type candidate struct {
		Brief
		group int
		zero  bool
		order int
	}
	var cands []candidate
	for i, c := range fields {
		if c.Name == "" || technicalName(c.Name) || indexedName(c.Name) {
			continue
		}
		group, ok := briefGroup(c.Name)
		if !ok {
			continue
		}
		b := Brief{Name: c.Name, Kind: c.Kind}
		zero := false
		switch c.Kind {
		case Scalar, Text:
			v := strings.TrimSpace(c.Value)
			if v == "" || opaqueValue(v) {
				continue
			}
			v = shortNumber(v)
			if utf8.RuneCountInString(v) > 40 {
				continue
			}
			b.Value = v
			zero = zeroish(v)
		case List, Object:
			b.Count = c.Count
			zero = c.Count == 0
		default:
			continue
		}
		cands = append(cands, candidate{Brief: b, group: group, zero: zero, order: i})
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if a.zero != b.zero {
			return !a.zero
		}
		if a.group != b.group {
			return a.group < b.group
		}
		return a.order < b.order
	})
	n := min(len(cands), briefLimit)
	brief := make([]Brief, 0, n)
	for i := 0; i < n; i++ {
		brief = append(brief, cands[i].Brief)
	}
	// 扁平化的字段名（Avatar0_0.level）在概况里只留最后一段；撞名了就都留着全名。
	labels := map[string]int{}
	for i := range brief {
		labels[shortLabel(brief[i].Name)]++
	}
	for i := range brief {
		if l := shortLabel(brief[i].Name); labels[l] == 1 {
			brief[i].Name = l
		}
	}
	if total < len(fields) {
		total = len(fields)
	}
	hidden := total - n
	if hidden < 0 {
		hidden = 0
	}
	return brief, hidden
}

// indexedName 看字段名是不是以数字下标收尾（数组元素、扁平路径的 .0 之类），这种不进概况。
func indexedName(name string) bool {
	toks := nameTokens(name)
	if len(toks) == 0 {
		return false
	}
	last := toks[len(toks)-1]
	for _, r := range last {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// shortLabel 把带点的扁平字段名缩成最后一段（Avatar0_0.level → level）；名字里本来没点的原样留着。
func shortLabel(name string) string {
	if !strings.Contains(name, ".") {
		return name
	}
	parts := strings.Split(name, ".")
	last := parts[len(parts)-1]
	if last == "" || strings.HasPrefix(last, "_") {
		return name
	}
	return last
}

// briefGroup 看字段名像哪一类。英文按词（camelCase、下划线、数字都算分隔）对，中文按包含。
func briefGroup(name string) (int, bool) {
	tokens := nameTokens(name)
	for _, r := range briefRules {
		if isASCII(r.key) {
			for _, tok := range tokens {
				if tok == r.key || len(r.key) >= 4 && strings.Contains(tok, r.key) {
					return r.group, true
				}
			}
			continue
		}
		if strings.Contains(name, r.key) {
			return r.group, true
		}
	}
	return 0, false
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 128 {
			return false
		}
	}
	return true
}

// nameTokens 拆字段名：大写字母、字母和数字交界、标点都当分隔。结果一律小写。
func nameTokens(name string) []string {
	var toks []string
	var b []rune
	flush := func() {
		if len(b) > 0 {
			toks = append(toks, strings.ToLower(string(b)))
			b = b[:0]
		}
	}
	var prev rune
	for _, r := range name {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && unicode.IsLower(prev):
			flush()
			b = append(b, r)
		case unicode.IsLetter(prev) != unicode.IsLetter(r) && prev != 0:
			flush()
			b = append(b, r)
		default:
			b = append(b, r)
		}
		prev = r
	}
	flush()
	return toks
}

func technicalName(name string) bool {
	if strings.HasPrefix(name, "_") || strings.Contains(name, "__") || strings.HasPrefix(name, "<") {
		return true
	}
	// 扁平路径的最后一段是下划线/尖括号开头的（_JSONObject、<...>），是内部数据，不算字段。
	if i := strings.LastIndex(name, "."); i >= 0 {
		if last := name[i+1:]; last == "" || strings.HasPrefix(last, "_") || strings.HasPrefix(last, "<") {
			return true
		}
	}
	for _, tok := range nameTokens(name) {
		if technicalTokens[tok] {
			return true
		}
	}
	return false
}

// opaqueValue 判断值是不是不是给人看的：GUID、很长的哈希/base64、十多位纯数字（ticks、时间戳、ID）。
func opaqueValue(v string) bool {
	if len(v) == 36 && strings.Count(v, "-") == 4 {
		return true
	}
	if len(v) >= 24 {
		all := true
		for _, r := range v {
			if !encodedChar(r) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	t := strings.TrimLeft(v, "+-")
	if len(t) < 12 {
		return false
	}
	for _, r := range t {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// shortNumber 把小数修短到最多两位：概况里看个大概，完整值在「全部内容」里。
func shortNumber(v string) string {
	if !strings.Contains(v, ".") {
		return v
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return v
	}
	s := strconv.FormatFloat(f, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

// zeroish 判断一个标量值是不是相当于「没有」。
func zeroish(v string) bool {
	switch strings.ToLower(v) {
	case "", "0", "false", "null", "none":
		return true
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return f == 0
	}
	return false
}
