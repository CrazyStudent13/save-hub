package summary

import (
	"fmt"
	"strings"
	"testing"
)

func briefNames(brief []Brief) string {
	var names []string
	for _, b := range brief {
		names = append(names, b.Name)
	}
	return strings.Join(names, ",")
}

// 概况只留几项像进度的：非零的排前面，按进度、等级、资源、时间的先后；ID、哈希、ticks、零值不占位置。
func TestBriefPicksProgressFields(t *testing.T) {
	data := []byte(`{"progress":15,"levels":2,"alice_level":3,"ex_level":7,"days":70,"money":1016149,` +
		`"time":0,"stories":[true,false,true],"stamina":0,"playerId":"abc","SavedDate":638931504775222279,"hash":"` +
		strings.Repeat("A", 40) + `"}`)
	res := Parse(data, false)
	if res.Format != FormatJSON {
		t.Fatalf("format = %q, want json", res.Format)
	}
	if got, want := briefNames(res.Brief), "progress,levels,alice_level,ex_level,money,days"; got != want {
		t.Fatalf("brief = %s, want %s", got, want)
	}
	if res.Hidden != 6 { // 12 个顶层字段里露了 6 个
		t.Errorf("hidden = %d, want 6", res.Hidden)
	}
}

// 列表/对象在概况里只给项数，不铺内容。
func TestBriefShowsContainersAsCounts(t *testing.T) {
	res := Parse([]byte(`{"stories":[true,false,true],"quests":{"a":1,"b":2}}`), false)
	if len(res.Brief) != 2 {
		t.Fatalf("brief = %+v, want two containers", res.Brief)
	}
	s, q := res.Brief[0], res.Brief[1]
	if s.Name != "stories" || s.Kind != List || s.Count != 3 || s.Value != "" {
		t.Errorf("stories = %+v", s)
	}
	if q.Name != "quests" || q.Kind != Object || q.Count != 2 || q.Value != "" {
		t.Errorf("quests = %+v", q)
	}
}

// 小数修短，技术字段和不是给人看的值跳过。
func TestBriefShortensDecimalsAndSkipsNoise(t *testing.T) {
	data := []byte(`{"playtime":4363.68410445665,"playerId":7,"guid":"x","version":3,` +
		`"SavedDate":638931504775222279,"progressText":"` + strings.Repeat("Z", 30) + `"}`)
	res := Parse(data, false)
	if len(res.Brief) != 1 || res.Brief[0].Name != "playtime" || res.Brief[0].Value != "4363.68" {
		t.Fatalf("brief = %+v, want only playtime 4363.68", res.Brief)
	}
	if res.Hidden != 5 {
		t.Errorf("hidden = %d, want 5", res.Hidden)
	}
}

// 中文字段名也认。
func TestBriefUnderstandsChineseNames(t *testing.T) {
	res := Parse([]byte(`{"游戏进度":12,"章节":3,"玩家等级":5,"金币":999}`), false)
	if got, want := briefNames(res.Brief), "游戏进度,章节,玩家等级,金币"; got != want {
		t.Fatalf("brief = %s, want %s", got, want)
	}
}

// 名字都不像进度就老实给空，界面会说挑不出。
func TestBriefEmptyWhenNothingMatches(t *testing.T) {
	res := Parse([]byte(`{"alpha":1,"beta":2}`), false)
	if len(res.Brief) != 0 || res.Hidden != 2 {
		t.Errorf("brief = %+v hidden = %d, want empty with 2 hidden", res.Brief, res.Hidden)
	}
}

// 全是零也还是有几项，只是排在后面；至少让用户知道有这些字段。
func TestBriefKeepsZeroFieldsWhenNothingElse(t *testing.T) {
	res := Parse([]byte(`{"progress":0,"level":0,"money":0}`), false)
	if got, want := briefNames(res.Brief), "progress,level,money"; got != want {
		t.Fatalf("brief = %s, want %s", got, want)
	}
}

// 顶层是列表：没有字段名可挑，概况为空，剩下多少项如实给出。
func TestBriefForListRootIsEmpty(t *testing.T) {
	res := Parse([]byte(`[1,2,3]`), false)
	if len(res.Brief) != 0 || res.Hidden != 3 {
		t.Errorf("brief = %+v hidden = %d, want empty with 3 hidden", res.Brief, res.Hidden)
	}
}

// 纯文本没有字段名，概况交给前端截前几行；这里不给 brief。
func TestBriefForTextRootIsEmpty(t *testing.T) {
	res := Parse([]byte("第一行\n第二行\n"), false)
	if res.Format != FormatText || len(res.Brief) != 0 || res.Hidden != 0 {
		t.Errorf("text: format = %q brief = %+v hidden = %d", res.Format, res.Brief, res.Hidden)
	}
}

// 配置文件的小节名也能对上（score、CLEAR 这种）。
func TestBriefFromINISections(t *testing.T) {
	res := Parse([]byte("[score]\nvalue = 10\n[other]\nname = x\n"), false)
	if res.Format != FormatINI || len(res.Brief) != 1 {
		t.Fatalf("format = %q brief = %+v", res.Format, res.Brief)
	}
	if b := res.Brief[0]; b.Name != "score" || b.Kind != Object || b.Count != 1 {
		t.Errorf("brief[0] = %+v, want score object of 1", b)
	}
	if res.Hidden != 1 {
		t.Errorf("hidden = %d, want 1", res.Hidden)
	}
}

// 扁平化的存档（字段名是带下标的路径）别让一堆 level.0、level.1 占满概况；
// 留下来的点号名字在概况里只显示最后一段。
func TestBriefSkipsIndexedFieldsAndShortensDottedNames(t *testing.T) {
	data := []byte(`{"Avatar0_0.configEquipSkill0.level.0":1,"Avatar0_0.configEquipSkill0.level.1":1,` +
		`"Avatar0_0.taskMag._TaskData":{"Task":{}},"Avatar0_0.level":9,"Avatar0_0.money":99999999,` +
		`"Avatar0_0.worldTimeMag.nowTime":"0038/06/12"}`)
	res := Parse(data, false)
	if got, want := briefNames(res.Brief), "level,money,nowTime"; got != want {
		t.Fatalf("brief = %s, want %s", got, want)
	}
	if res.Brief[0].Value != "9" || res.Brief[2].Value != "0038/06/12" {
		t.Errorf("brief = %+v", res.Brief)
	}
	// 缩完撞名的就保留全名，免得看不出是哪一项。
	dup := Parse([]byte(`{"A.level":1,"B.level":2}`), false)
	if got, want := briefNames(dup.Brief), "A.level,B.level"; got != want {
		t.Fatalf("duplicate labels: brief = %s, want %s", got, want)
	}
}

// 顶层字段多到展示树装不下时，概况也要能挑到排在后面的 level、money。
func TestBriefSeesFieldsBeyondTheDisplayedChildren(t *testing.T) {
	var b strings.Builder
	b.WriteString("{")
	for i := 0; i < MaxChildren+20; i++ {
		fmt.Fprintf(&b, `"pad%d":%d,`, i, i)
	}
	b.WriteString(`"level":9,"money":500}`)
	res := Parse([]byte(b.String()), false)
	if res.Format != FormatJSON || res.Root == nil {
		t.Fatalf("format = %q root = %v", res.Format, res.Root)
	}
	if len(res.Root.Children) != MaxChildren {
		t.Fatalf("displayed children = %d, want %d", len(res.Root.Children), MaxChildren)
	}
	if got, want := briefNames(res.Brief), "level,money"; got != want {
		t.Fatalf("brief = %s, want %s", got, want)
	}
	if want := res.Root.Count - 2; res.Hidden != want {
		t.Errorf("hidden = %d, want %d", res.Hidden, want)
	}
}
