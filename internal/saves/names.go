package saves

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// autoName 判断名字（不含扩展名）像不像自动存档：按大小写、下划线、括号、字母和数字的交界拆词，
// 出现 auto/autosave/quick/continue 就算。auto-1、autosave2、[SAVE]AUTO、saveAuto、data_continue 都能认出来。
func autoName(stem string) bool {
	words := nameWords(stem)
	for i, w := range words {
		switch w {
		case "auto", "autosave", "quick", "quicksave", "autocontinue":
			return true
		case "continue":
			// 「继续游戏」那种自动存档一般就叫 continue，或者以它收尾（data_continue）。
			// 放在前面的 ContinueStory 这种普通名字不算。
			if i == len(words)-1 {
				return true
			}
		}
	}
	return false
}

// nameWords 把名字拆成小写词。camelCase（saveAuto、AutoSave）、括号、横线、空格和字母数字交界都算分隔，
// 这样不会把 automatic 之类的普通单词误认成 auto。
func nameWords(s string) []string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for _, r := range s {
		switch {
		case unicode.IsLetter(r):
			if unicode.IsUpper(r) && len(cur) > 0 {
				last := cur[len(cur)-1]
				if unicode.IsLower(last) || unicode.IsDigit(last) {
					flush()
				}
			}
			cur = append(cur, r)
		case unicode.IsDigit(r):
			if len(cur) > 0 && unicode.IsLetter(cur[len(cur)-1]) {
				flush()
			}
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return words
}

// 扁平/编号式文件名：<名字><编号>_<子编号>，名字必须以字母收尾（Avatar0_0、StreamData0_0）。
var patternA = regexp.MustCompile(`^(.+?\p{L})(\d+)_(\d+)$`)

// 存档按文件夹分：文件夹名是数字（1、02）或者 save1/slot2/record3/auto1 这种，一个文件夹就是一个存档位。
var slotDirRe = regexp.MustCompile(`^(?:(save|slot|record|profile|user|data|auto)[ _-]*)?(\d+)$`)

// 名字末尾的编号：<名字>_<编号> 或 <名字>-<编号> 或 <名字> <编号>。
var trailingNum = regexp.MustCompile(`^(.*?)[_\-\s](\d+)$`)

// 名字末尾直接跟编号、且以 save / 存档 收尾：PlayerSave1、Save01、AutoSave2；不带分隔符。
var numberedSave = regexp.MustCompile(`(?i)^(.*?(?:save|存档))(\d+)$`)
var digitsOnly = regexp.MustCompile(`^\d+$`)
var trailingDigits = regexp.MustCompile(`^(.*?)(\d+)$`)
var renpySuffix = regexp.MustCompile(`(?i)-lt\d+$`)
var autoLabelNum = regexp.MustCompile(`(?i)auto\s*[_-]?(\d+)`)

// anyAuto 判断一组文件里有没有名字像自动存档的。
func anyAuto(files []File) bool {
	for _, f := range files {
		_, stem, _ := fileParts(f)
		if autoName(stem) {
			return true
		}
	}
	return false
}

// pickPrimary 在一个存档位的文件里挑主要文件：优先名字里有 info、save、player、profile 的。
func pickPrimary(files []File) File {
	best := files[0]
	bestScore := primaryScore(best.Name)
	for _, f := range files[1:] {
		s := primaryScore(f.Name)
		if s > bestScore || s == bestScore && f.Name < best.Name {
			best, bestScore = f, s
		}
	}
	return best
}

func primaryScore(name string) int {
	b := strings.ToLower(path.Base(name))
	stem := strings.TrimSuffix(b, path.Ext(b))
	score := 0
	switch {
	case strings.Contains(stem, "info"):
		score += 100
	case strings.Contains(stem, "save") || strings.Contains(stem, "profile"):
		score += 60
	case strings.Contains(stem, "player"):
		score += 50
	case strings.Contains(stem, "data"):
		score += 30
	}
	switch {
	case strings.Contains(stem, "config"), strings.Contains(stem, "setting"):
		score -= 100
	case sidecarRe.MatchString(stem):
		score -= 200 // 附属文件只跟着主存档走，不能当主文件
	}
	return score
}

// labelFromFile 给没有组名的存档位起个名字。
func labelFromFile(primary File, auto bool) string {
	stem := strings.TrimSuffix(path.Base(primary.Name), path.Ext(primary.Name))
	// Ren'Py 的 -LT1 后缀去掉，auto-1-LT1 → auto-1。
	stem2 := renpySuffix.ReplaceAllString(stem, "")
	// [SAVE]<uuid> 这种：用一小段编号区分，比整串 UUID 好认。
	if strings.HasPrefix(strings.ToUpper(stem), "[SAVE]") {
		rest := []rune(stem[len("[SAVE]"):])
		if auto {
			return "自动存档"
		}
		if len(rest) > 8 {
			rest = rest[:8]
		}
		if len(rest) > 0 {
			return "存档 " + string(rest)
		}
		return "存档"
	}
	if m := trailingNum.FindStringSubmatch(stem2); m != nil {
		label := "存档 " + m[2]
		if auto {
			label = "自动存档 " + m[2]
		}
		return label
	}
	if digitsOnly.MatchString(stem2) {
		if auto {
			return "自动存档 " + stem2
		}
		return "存档 " + stem2
	}
	// auto-1 / autosave2 这种：取 auto 后面的数字。
	if auto {
		if m := autoLabelNum.FindStringSubmatch(stem2); m != nil {
			return "自动存档 " + m[1]
		}
		return "自动存档"
	}
	if len([]rune(stem2)) > 24 {
		stem2 = string([]rune(stem2)[:24]) + "…"
	}
	return stem2
}

// lessLabel 把「存档 2」排在「存档 10」前面：同前缀的数字按大小比。
func lessLabel(a, b string) bool {
	pa, na := splitLabel(a)
	pb, nb := splitLabel(b)
	if pa == pb && na >= 0 && nb >= 0 {
		return na < nb
	}
	// 带数字的排在没数字的前面。
	if (na >= 0) != (nb >= 0) {
		return na >= 0
	}
	return a < b
}

func splitLabel(s string) (string, int) {
	if i := strings.LastIndex(s, " "); i >= 0 {
		if n, err := strconv.Atoi(s[i+1:]); err == nil {
			return s[:i], n
		}
	}
	return s, -1
}
