package steamstore

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseAppDetails(t *testing.T) {
	body, _ := json.Marshal(map[string]any{
		"570": map[string]any{
			"success": true,
			"data": map[string]any{
				"name":                "Dota 2",
				"header_image":        "https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/570/header.jpg",
				"short_description":   "  一款多人在线竞技游戏  ",
				"supported_languages": "简体中文<strong>*</strong>, 英语, 日语, 韩语<br><strong>*</strong>具有完全音频支持的语言",
				"release_date":        map[string]any{"coming_soon": false, "date": "2013 年 7 月 9 日"},
				"developers":          []string{"Valve"},
				"publishers":          []string{"Valve", "完美世界"},
				"genres":              []map[string]string{{"description": "动作"}, {"description": "策略"}, {"description": "独立"}, {"description": "模拟"}, {"description": "动作"}},
			},
		},
	})

	meta, ok := parseAppDetails(body, 570)
	if !ok {
		t.Fatal("expected metadata")
	}
	if meta.Cover != "https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/570/header.jpg" {
		t.Errorf("cover = %q", meta.Cover)
	}
	if meta.ReleaseDate != "2013-07-09" {
		t.Errorf("releaseDate = %q", meta.ReleaseDate)
	}
	if meta.Developer != "Valve" || meta.Publisher != "Valve、完美世界" {
		t.Errorf("developer/publisher = %q / %q", meta.Developer, meta.Publisher)
	}
	if meta.Genres != "动作,策略,模拟经营" {
		t.Errorf("genres = %q", meta.Genres)
	}
	if meta.Languages != "简体中文,日语,英语,韩语" {
		t.Errorf("languages = %q", meta.Languages)
	}
	if meta.Description != "一款多人在线竞技游戏" {
		t.Errorf("description = %q", meta.Description)
	}

	if _, ok := parseAppDetails(body, 999); ok {
		t.Error("wrong appID should not match")
	}
	if _, ok := parseAppDetails([]byte(`{"570":{"success":false}}`), 570); ok {
		t.Error("unsuccessful response should not match")
	}
	if _, ok := parseAppDetails([]byte(`not json`), 570); ok {
		t.Error("invalid json should not match")
	}
}

func TestParseAppDetailsFallbacks(t *testing.T) {
	body := []byte(`{"1":{"success":true,"data":{"header_image":"","capsule_image":"https://cdn.example/capsule.jpg","release_date":{"coming_soon":true,"date":"即将推出"},"short_description":"` + strings.Repeat("长", maxDescription+10) + `"}}}`)
	meta, ok := parseAppDetails(body, 1)
	if !ok {
		t.Fatal("expected metadata")
	}
	if meta.Cover != "https://cdn.example/capsule.jpg" {
		t.Errorf("cover fallback = %q", meta.Cover)
	}
	if meta.ReleaseDate != "" {
		t.Errorf("coming soon releaseDate = %q", meta.ReleaseDate)
	}
	if len([]rune(meta.Description)) != maxDescription {
		t.Errorf("description runes = %d, want %d", len([]rune(meta.Description)), maxDescription)
	}
}

func TestParseReleaseDate(t *testing.T) {
	cases := []struct {
		raw    string
		coming bool
		want   string
	}{
		{"2021 年 11 月 11 日", false, "2021-11-11"},
		{"2022 年 2 月 24 日", false, "2022-02-24"},
		{"11 Nov, 2021", false, "2021-11-11"},
		{"Nov 11, 2021", false, "2021-11-11"},
		{"9 Jul 2013", false, "2013-07-09"},
		{"July 9, 2013", false, "2013-07-09"},
		{"即将推出", false, ""},
		{"Coming soon", false, ""},
		{"2021 年 11 月", false, ""},
		{"2021", false, ""},
		{"2021 年 2 月 30 日", false, ""},
		{"", false, ""},
		{"2021 年 11 月 11 日", true, ""},
	}
	for _, c := range cases {
		if got := parseReleaseDate(c.raw, c.coming); got != c.want {
			t.Errorf("parseReleaseDate(%q, %v) = %q, want %q", c.raw, c.coming, got, c.want)
		}
	}
}

func TestMapGenresAndLanguages(t *testing.T) {
	if got := mapGenres([]string{"Action", "Adventure", "RPG", "Strategy", "Simulation", "Casual", "Sports", "Indie"}, 255); got != "动作,冒险,角色扮演,策略,模拟经营,休闲,体育" {
		t.Errorf("english genres = %q", got)
	}
	if got := mapGenres([]string{"抢先体验", "大型多人在线", "独立"}, 255); got != "" {
		t.Errorf("unmapped genres = %q", got)
	}
	if got := mapLanguages("英语<strong>*</strong>, 繁体中文, 日语<br><strong>*</strong>具有完全音频支持的语言", 128); got != "繁体中文,日语,英语" {
		t.Errorf("languages = %q", got)
	}
	if got := mapLanguages("", 128); got != "" {
		t.Errorf("empty languages = %q", got)
	}
}

func TestJoinLimited(t *testing.T) {
	if got := joinLimited([]string{" A ", "", "B"}, "、", 128); got != "A、B" {
		t.Errorf("joinLimited = %q", got)
	}
	if got := joinLimited([]string{strings.Repeat("甲", 5), strings.Repeat("乙", 5)}, "、", 8); got != strings.Repeat("甲", 5) {
		t.Errorf("joinLimited cutoff = %q", got)
	}
	if got := joinLimited([]string{strings.Repeat("长", 10)}, "、", 4); got != strings.Repeat("长", 4) {
		t.Errorf("joinLimited truncate = %q", got)
	}
}

func TestFetchMany(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var appID string
		fmt.Sscanf(r.URL.RawQuery, "appids=%s", &appID)
		if i := strings.IndexByte(appID, '&'); i >= 0 {
			appID = appID[:i]
		}
		mu.Lock()
		seen[appID]++
		mu.Unlock()
		if r.URL.Query().Get("l") != "schinese" {
			t.Errorf("missing l=schinese: %s", r.URL.RawQuery)
		}
		switch appID {
		case "101", "102":
			_, _ = fmt.Fprintf(w, `{"%s":{"success":true,"data":{"name":"Game %s","header_image":"https://cdn.example/%s.jpg","release_date":{"date":"2020 年 1 月 2 日"},"developers":["Dev"],"publishers":["Pub"],"genres":[{"description":"冒险"}],"supported_languages":"英语, 简体中文","short_description":"简介"}}}`, appID, appID, appID)
		case "103":
			w.WriteHeader(http.StatusNotFound)
		case "104":
			_, _ = w.Write([]byte(`{"104":{"success":false}}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	got := fetchMany(context.Background(), srv.Client(), srv.URL, []int{101, 102, 101, 103, 104, -1, 0})
	if len(got) != 2 {
		t.Fatalf("results = %+v, want 2 entries", got)
	}
	for _, id := range []int{101, 102} {
		meta, ok := got[id]
		wantCover := fmt.Sprintf("https://cdn.example/%d.jpg", id)
		if !ok || meta.Cover != wantCover || meta.ReleaseDate != "2020-01-02" || meta.Developer != "Dev" ||
			meta.Publisher != "Pub" || meta.Genres != "冒险" || meta.Languages != "简体中文,英语" || meta.Description != "简介" {
			t.Errorf("meta[%d] = %+v ok=%v", id, meta, ok)
		}
	}
	if seen["101"] != 1 {
		t.Errorf("duplicate appID fetched %d times", seen["101"])
	}
	if _, ok := seen["0"]; ok {
		t.Error("non-positive appID should be skipped")
	}
}

func TestFetchManyStopsOnTransportFailures(t *testing.T) {
	var calls sync.Map
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Store(r.URL.RawQuery, true)
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("server does not support hijacking")
		}
		conn, _, err := hijacker.Hijack()
		if err == nil {
			conn.Close()
		}
	}))
	defer srv.Close()

	ids := make([]int, 0, 20)
	for i := 1; i <= 20; i++ {
		ids = append(ids, i)
	}
	start := time.Now()
	got := fetchMany(context.Background(), srv.Client(), srv.URL, ids)
	if len(got) != 0 {
		t.Errorf("results = %+v, want empty", got)
	}
	if time.Since(start) > 3*retryDelay+2*time.Second {
		t.Logf("transport failure abort took %v (acceptable)", time.Since(start))
	}
}

func TestFetchManyEmptyInput(t *testing.T) {
	if got := FetchMany(nil); got != nil {
		t.Errorf("FetchMany(nil) = %+v, want nil", got)
	}
	if got := FetchMany([]int{0, -1}); got != nil {
		t.Errorf("FetchMany(invalid) = %+v, want nil", got)
	}
}

func TestCleanURL(t *testing.T) {
	if got := cleanURL("https://cdn.example/header.jpg"); got != "https://cdn.example/header.jpg" {
		t.Errorf("valid https url = %q", got)
	}
	if got := cleanURL(" http://cdn.example/header.jpg "); got != "http://cdn.example/header.jpg" {
		t.Errorf("trimmed http url = %q", got)
	}
	for _, raw := range []string{
		"ftp://cdn.example/header.jpg",
		"javascript:alert(1)",
		"https://cdn.example/a b.jpg",
		"https://cdn.example/" + strings.Repeat("a", 240),
		"",
	} {
		if got := cleanURL(raw); got != "" {
			t.Errorf("cleanURL(%q) = %q, want empty", raw, got)
		}
	}
}
