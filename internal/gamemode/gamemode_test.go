package gamemode

import "testing"

func TestClassifyOnline(t *testing.T) {
	cases := []struct {
		name, appID string
		exe         []string
		install     string
		save        string
	}{
		{name: "Naraka"},
		{name: "永劫无间"},
		{name: "Mecha BREAK"},
		{name: "Marvel"},
		{name: "UAGame"},
		{name: "Calabiyau"},
		{name: "雀魂麻將"},
		{name: "Endfield"},
		{name: "勝利女神：妮姬"},
		{name: "原神"},
		{name: "Honkai: Star Rail"},
		{name: "绝区零"},
		{name: "Wuthering Waves"},
		{name: "无限暖暖"},
		{name: "Delta Force"},
		{name: "Once Human"},
		{name: "燕云十六声"},
		{name: "The First Descendant"},
		{name: "随便什么名字", appID: "1282270"},
		{name: "随便什么名字", exe: []string{"naraka.exe"}},
		{name: "随便什么名字", install: `D:\Games\Mecha BREAK`},
		{name: "随便什么名字", save: `D:\Games\Marvel\Saved`},
	}
	for _, c := range cases {
		if got := Classify(c.name, c.appID, c.exe, c.install, c.save); got != Online {
			t.Errorf("Classify(%q, appid=%q, exe=%v, install=%q, save=%q) = %q, want online", c.name, c.appID, c.exe, c.install, c.save, got)
		}
	}
}

func TestClassifyHybrid(t *testing.T) {
	cases := []struct {
		name, appID string
		install     string
	}{
		{name: "Grand Theft Auto V"},
		{name: "Red Dead Redemption 2"},
		{name: "JUMP_FORCE"},
		{name: "Vindictus"},
		{name: "随便什么名字", appID: "271590"},
		{name: "随便什么名字", install: `E:\steam\steamapps\common\JUMP FORCE`},
	}
	for _, c := range cases {
		if got := Classify(c.name, c.appID, nil, c.install, ""); got != Hybrid {
			t.Errorf("Classify(%q, appid=%q, install=%q) = %q, want hybrid", c.name, c.appID, c.install, got)
		}
	}
}

// 离线单机、名字相近的单机不能误判；没命中就返回空。
func TestClassifyDoesNotGuessBySubstring(t *testing.T) {
	cases := []struct {
		name, appID string
		install     string
	}{
		{name: "SenrenBanka"},
		{name: "b1"},
		{name: "Marvel's Spider-Man", appID: "1817070"},
		{name: "Marvels Spider Man"},
		{name: "Naraka-like single player game"},
		{name: "Random Game", install: `D:\Games\Marvelous`},
		{name: "Random Game", appID: "999999999"},
	}
	for _, c := range cases {
		if got := Classify(c.name, c.appID, nil, c.install, ""); got != "" {
			t.Errorf("Classify(%q, appid=%q, install=%q) = %q, want empty", c.name, c.appID, c.install, got)
		}
	}
}
