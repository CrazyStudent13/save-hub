package saves

import (
	"path"
	"regexp"
	"strconv"
)

// WOLF RPG Editor 的存档：SaveDataNN.sav 一格一个，SaveData999.sav 是自动存档；
// System.sav 是全局系统数据，已经被 isNoise 当非存档处理。
var wolfSave = regexp.MustCompile(`(?i)^savedata(\d+)\.sav$`)

// ruleWolfRPG 把 SaveDataNN.sav 拆成独立存档位，按游戏内槽位编号命名，避免同秒写入被并成一格。
func ruleWolfRPG(a *analyzer) {
	for _, f := range a.cands {
		if a.used[f.Name] {
			continue
		}
		m := wolfSave.FindStringSubmatch(path.Base(f.Name))
		if m == nil {
			continue
		}
		n, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		auto := n == 999
		label := "存档 " + strconv.Itoa(n)
		if auto {
			label = "自动存档"
		}
		a.add(fileSlotKey(f), label, auto, f)
	}
}
