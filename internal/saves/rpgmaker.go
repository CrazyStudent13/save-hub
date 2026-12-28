package saves

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// RPG Maker 的玩家存档文件：MV/MZ 是 fileN.rpgsave / fileN.rmmzsave（MZ 的 file0 是自动存档）；
// XP / VX / VX Ace / 2000 / 2003 是 SaveN.rxdata / rvdata / rvdata2 / lsd。
var (
	rpgModernFile = regexp.MustCompile(`(?i)^file(\d+)\.(rpgsave|rmmzsave)$`)
	rpgLegacyFile = regexp.MustCompile(`(?i)^save(\d+)\.(rvdata2|rvdata|rxdata|lsd)$`)
	rpgModernExt  = map[string]bool{".rpgsave": true, ".rmmzsave": true}
	rpgLegacyExt  = map[string]bool{".rvdata2": true, ".rvdata": true, ".rxdata": true, ".lsd": true}
)

// IsRPGMakerModernSave 判断文件名是不是 RPG Maker MV/MZ 的玩家存档（fileN.rpgsave / fileN.rmmzsave）。
// 扫描安装目录和在快照里分存档位共用这一份规则。
func IsRPGMakerModernSave(name string) bool {
	return rpgModernFile.MatchString(path.Base(name))
}

// IsRPGMakerLegacySave 判断文件名是不是老 RPG Maker 的玩家存档
// （SaveN.rxdata / rvdata / rvdata2 / lsd）。
func IsRPGMakerLegacySave(name string) bool {
	return rpgLegacyFile.MatchString(path.Base(name))
}

// IsRPGMakerSave 判断文件名是不是 RPG Maker 的玩家存档（MV/MZ 或老引擎都算）。
func IsRPGMakerSave(name string) bool {
	return IsRPGMakerModernSave(name) || IsRPGMakerLegacySave(name)
}

// RPGMakerModernSlot 解析 MV/MZ 存档文件名里的槽号和扩展名（不带点，小写）。
func RPGMakerModernSlot(name string) (int, string, bool) {
	m := rpgModernFile.FindStringSubmatch(path.Base(name))
	if m == nil {
		return 0, "", false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, "", false
	}
	return n, strings.ToLower(m[2]), true
}

// ruleRPGMaker 处理 RPG Maker 的玩家存档位：一个 fileN / SaveN 就是一格，不能和同秒的
// global/config/common 合并，也不能被自动存档环规则误判（玩家填满 10 格以上后很容易出现回卷）。
func ruleRPGMaker(a *analyzer) {
	for _, f := range a.cands {
		if a.used[f.Name] {
			continue
		}
		base := path.Base(f.Name)
		if m := rpgModernFile.FindStringSubmatch(base); m != nil {
			n, _ := strconv.Atoi(m[1])
			auto := n == 0
			label := "存档 " + strconv.Itoa(n)
			if auto {
				label = "自动存档 0"
			}
			a.add("rpg:"+strings.ToLower(f.Name), label, auto, f)
			continue
		}
		if m := rpgLegacyFile.FindStringSubmatch(base); m != nil {
			n, _ := strconv.Atoi(m[1])
			a.add("rpg:"+strings.ToLower(f.Name), "存档 "+strconv.Itoa(n), false, f)
		}
	}
}
