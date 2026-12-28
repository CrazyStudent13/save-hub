package saves

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// AI6WIN 的存档位：同一编号的 FLAGNNN、SaveDataNNN.dat、selNNN、thmNNN 是同一格存档。
// 编号从 1 开始：001..100 是手动存档，101..110 是快速存档，111..120 是自动存档。
// 编号 000 和 onemes.dat 是全局数据（已读文本、设置等），超出 120 的是旧版残留文件，都不是当前存档位。
var (
	ai6WinFlag = regexp.MustCompile(`(?i)^flag(\d{3})$`)
	ai6WinData = regexp.MustCompile(`(?i)^savedata(\d{3})\.dat$`)
	ai6WinSel  = regexp.MustCompile(`(?i)^sel(\d{3})$`)
	ai6WinThm  = regexp.MustCompile(`(?i)^thm(\d{3})$`)
)

func ai6WinNumber(base string) (num, kind string, ok bool) {
	switch {
	case ai6WinFlag.MatchString(base):
		return ai6WinFlag.FindStringSubmatch(base)[1], "flag", true
	case ai6WinData.MatchString(base):
		return ai6WinData.FindStringSubmatch(base)[1], "savedata", true
	case ai6WinSel.MatchString(base):
		return ai6WinSel.FindStringSubmatch(base)[1], "sel", true
	case ai6WinThm.MatchString(base):
		return ai6WinThm.FindStringSubmatch(base)[1], "thm", true
	}
	return "", "", false
}

// isAI6WinLayout 看文件集合是不是 AI6WIN 的存档布局。只有同时出现带编号的
// FLAG 和 SaveData*.dat 才算，免得影响别的游戏。
func isAI6WinLayout(files []File) bool {
	flag, data := false, false
	for _, f := range files {
		base := path.Base(f.Name)
		if ai6WinFlag.MatchString(base) {
			flag = true
		}
		if ai6WinData.MatchString(base) {
			data = true
		}
	}
	return flag && data
}

// ruleAI6Win 按共有编号把 FLAG / SaveData / sel / thm 合成一个存档位。
// 存档是否占用只看 SaveData 是否大于 4 字节：空位会留下 4 字节占位文件，
// 删除存档后还可能残留大的 sel 文件，不能把这种残留当存档。
func ruleAI6Win(a *analyzer) {
	if !isAI6WinLayout(a.cands) {
		return
	}
	type ai6Group struct {
		files    []File
		hasSaves bool
	}
	groups := map[string]*ai6Group{}
	var keys []string
	for _, f := range a.cands {
		if a.used[f.Name] {
			continue
		}
		num, kind, ok := ai6WinNumber(path.Base(f.Name))
		if !ok {
			continue
		}
		key := path.Dir(f.Name) + "\x00" + num
		g := groups[key]
		if g == nil {
			g = &ai6Group{}
			groups[key] = g
			keys = append(keys, key)
		}
		g.files = append(g.files, f)
		if kind == "savedata" && f.Size > 4 {
			g.hasSaves = true
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		g := groups[key]
		parts := strings.SplitN(key, "\x00", 2)
		dir, num := parts[0], parts[1]
		n, _ := strconv.Atoi(num)
		if n < 1 || n > 120 || !g.hasSaves {
			a.putOther(g.files...)
			continue
		}
		auto := n >= 101
		var label string
		switch {
		case n <= 100:
			label = fmt.Sprintf("存档 %02d", n)
		case n <= 110:
			label = fmt.Sprintf("快速存档 %02d", n-100)
		default:
			label = fmt.Sprintf("自动存档 %02d", n-110)
		}
		for _, f := range g.files {
			a.add("ai6win:"+dir+":"+num, label, auto, f)
		}
	}
	for _, f := range a.cands {
		if a.used[f.Name] {
			continue
		}
		if strings.EqualFold(path.Base(f.Name), "onemes.dat") {
			a.putOther(f)
		}
	}
}
