// Package gamemode 用一份保守的已知名单，判断一款游戏是「纯网游/在线服务」，
// 还是「单机为主、带在线模式」。
//
// 不靠关键词或文件特征猜：反作弊、WebView、mmkv 在单机游戏里也常见，
// 名字里带 Online 的也可能是单机。只认 Steam AppID 或规范化后完全相等的
// 游戏名/exe 名/安装目录名/存档目录名，没命中就返回空（按普通单机处理）。
package gamemode

import (
	"path/filepath"
	"strings"
	"unicode"
)

// Mode 是游戏的游玩模式。空字符串表示没有识别的普通单机。
type Mode string

const (
	// Online 是纯网游/在线服务：进度主要存在服务器，本地目录里通常只有设置和缓存。
	Online Mode = "online"
	// Hybrid 是买断制单机为主、带在线模式：本地有真实的单机存档，不能当纯网游跳过。
	Hybrid Mode = "hybrid"
)

type entry struct {
	mode  Mode
	appID string // 没核实过的留空
	names []string
}

// known 是内置的已知游戏名单。匹配 AppID 时最可靠；没有 AppID 的按规范化名字。
// 只收确实有在线服务、且用户可能会装到的；以后可以往这里加或改成从服务端拉。
var known = []entry{
	{Online, "1203220", []string{"Naraka", "NARAKA BLADEPOINT", "永劫无间"}},
	{Online, "2452280", []string{"Mecha BREAK", "解限机"}},
	{Online, "2767030", []string{"Marvel", "Marvel Rivals", "漫威争锋"}},
	{Online, "2073620", []string{"UAGame", "Arena Breakout", "Arena Breakout Infinite", "暗区突围", "暗区突围无限"}},
	{Online, "1282270", []string{"Calabiyau", "Strinova", "卡拉彼丘"}},
	{Online, "1329410", []string{"雀魂麻將", "雀魂麻将", "Mahjong Soul", "Jantama_MahjongSoul"}},
	{Online, "4732690", []string{"Endfield", "Arknights Endfield", "明日方舟终末地"}},
	{Online, "", []string{"NIKKE", "GODDESS OF VICTORY NIKKE", "勝利女神：妮姬", "胜利女神：妮姬"}},
	{Online, "", []string{"Genshin Impact", "原神"}},
	{Online, "", []string{"Honkai: Star Rail", "崩坏：星穹铁道", "崩坏星穹铁道"}},
	{Online, "", []string{"Zenless Zone Zero", "绝区零"}},
	{Online, "", []string{"Wuthering Waves", "鸣潮"}},
	{Online, "", []string{"Infinity Nikki", "无限暖暖"}},
	{Online, "", []string{"Delta Force", "三角洲行动"}},
	{Online, "", []string{"Once Human", "七日世界"}},
	{Online, "", []string{"Where Winds Meet", "燕云十六声"}},
	{Online, "", []string{"The First Descendant", "第一后裔"}},

	{Hybrid, "271590", []string{"Grand Theft Auto V", "GTA V", "GTAV"}},
	{Hybrid, "1174180", []string{"Red Dead Redemption 2", "RDR2"}},
	{Hybrid, "816020", []string{"JUMP FORCE", "JUMP_FORCE"}},
	{Hybrid, "", []string{"Vindictus", "洛奇英雄传：反抗命运"}},
}

// Classify 返回这款游戏的游玩模式；不在名单里返回空字符串。
// name、Steam AppID、exe 名、安装目录、存档目录都可以作为线索，按 AppID 优先。
func Classify(name, appID string, exeNames []string, installDir, savePath string) Mode {
	appID = strings.TrimSpace(appID)
	if appID != "" {
		for _, e := range known {
			if e.appID != "" && e.appID == appID {
				return e.mode
			}
		}
	}
	var candidates []string
	candidates = append(candidates, name)
	for _, exe := range exeNames {
		candidates = append(candidates, strings.TrimSuffix(exe, filepath.Ext(exe)))
	}
	for _, dir := range []string{installDir, savePath} {
		if strings.TrimSpace(dir) != "" {
			clean := filepath.Clean(dir)
			candidates = append(candidates, filepath.Base(clean), filepath.Base(filepath.Dir(clean)))
		}
	}
	for _, c := range candidates {
		norm := normalize(c)
		if norm == "" {
			continue
		}
		for _, e := range known {
			for _, alias := range e.names {
				if norm == normalize(alias) {
					return e.mode
				}
			}
		}
	}
	return ""
}

// normalize 只留字母和数字并转小写：「NARAKA: BLADEPOINT」和「永劫无间」各自成一串，
// 标点、空格和大小写都不影响比较，但不做子串匹配。
func normalize(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}
