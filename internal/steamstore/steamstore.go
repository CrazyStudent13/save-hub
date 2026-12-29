// Package steamstore 从 Steam 商店公开接口读取游戏资料：封面、首发日期、开发商、发行商、类型、支持语言和简介。
// 只按 Steam AppID 查询，失败时返回空结果，不影响上传游戏名称等基础资料。
package steamstore

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// Meta 是一款 Steam 游戏的补充资料，字段为空表示接口没返回或解析不了。
type Meta struct {
	Cover       string
	ReleaseDate string // YYYY-MM-DD
	Developer   string
	Publisher   string
	Genres      string
	Languages   string
	Description string
}

const (
	appDetailsURL    = "https://store.steampowered.com/api/appdetails"
	fetchWorkers     = 6
	requestTimeout   = 10 * time.Second
	overallTimeout   = 45 * time.Second
	maxResponseBytes = 2 << 20
	maxDescription   = 2000
	retryDelay       = 1500 * time.Millisecond
)

var httpClient = &http.Client{Timeout: requestTimeout}

// FetchMany 并发查询多款游戏的 Steam 资料，返回 appid → 资料；查不到的不放进结果。
// 网络不通或接口异常时尽早停止，剩下的直接跳过，不阻塞上传。
func FetchMany(appIDs []int) map[int]Meta {
	ids := uniqueAppIDs(appIDs)
	if len(ids) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), overallTimeout)
	defer cancel()
	return fetchMany(ctx, httpClient, appDetailsURL, ids)
}

func uniqueAppIDs(appIDs []int) []int {
	seen := map[int]bool{}
	out := make([]int, 0, len(appIDs))
	for _, id := range appIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func fetchMany(parent context.Context, client *http.Client, baseURL string, ids []int) map[int]Meta {
	ids = uniqueAppIDs(ids)
	if len(ids) == 0 {
		return map[int]Meta{}
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	tasks := make(chan int)
	var mu sync.Mutex
	results := make(map[int]Meta)
	var transportFailures atomic.Int32
	var wg sync.WaitGroup

	workers := min(fetchWorkers, len(ids))
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range tasks {
				if ctx.Err() != nil {
					return
				}
				meta, ok, transportErr := fetchOne(ctx, client, baseURL, id)
				if transportErr {
					if transportFailures.Add(1) >= 3 {
						cancel()
						return
					}
					continue
				}
				if ok {
					mu.Lock()
					results[id] = meta
					mu.Unlock()
				}
			}
		}()
	}

	for _, id := range ids {
		select {
		case <-ctx.Done():
		case tasks <- id:
		}
		if ctx.Err() != nil {
			break
		}
	}
	close(tasks)
	wg.Wait()
	return results
}

func fetchOne(ctx context.Context, client *http.Client, baseURL string, appID int) (meta Meta, ok bool, transportErr bool) {
	endpoint := fmt.Sprintf("%s?appids=%d&l=schinese", baseURL, appID)
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return Meta{}, false, true
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
		req.Header.Set("User-Agent", "SaveHub")
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return Meta{}, false, true
			}
			if attempt == 0 {
				if !sleepCtx(ctx, retryDelay) {
					return Meta{}, false, true
				}
				continue
			}
			return Meta{}, false, true
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		resp.Body.Close()
		if readErr != nil {
			if attempt == 0 && sleepCtx(ctx, retryDelay) {
				continue
			}
			return Meta{}, false, true
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			if attempt == 0 && sleepCtx(ctx, retryDelay) {
				continue
			}
			return Meta{}, false, false
		}
		if resp.StatusCode != http.StatusOK {
			return Meta{}, false, false
		}
		meta, ok := parseAppDetails(body, appID)
		return meta, ok, false
	}
	return Meta{}, false, false
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

type appDetailsResponse map[string]struct {
	Success bool `json:"success"`
	Data    *struct {
		Name               string `json:"name"`
		HeaderImage        string `json:"header_image"`
		CapsuleImage       string `json:"capsule_image"`
		ShortDescription   string `json:"short_description"`
		SupportedLanguages string `json:"supported_languages"`
		ReleaseDate        struct {
			ComingSoon bool   `json:"coming_soon"`
			Date       string `json:"date"`
		} `json:"release_date"`
		Developers []string `json:"developers"`
		Publishers []string `json:"publishers"`
		Genres     []struct {
			Description string `json:"description"`
		} `json:"genres"`
	} `json:"data"`
}

func parseAppDetails(body []byte, appID int) (Meta, bool) {
	var resp appDetailsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return Meta{}, false
	}
	entry, ok := resp[strconv.Itoa(appID)]
	if !ok || !entry.Success || entry.Data == nil {
		return Meta{}, false
	}
	d := entry.Data
	genreNames := make([]string, 0, len(d.Genres))
	for _, genre := range d.Genres {
		genreNames = append(genreNames, genre.Description)
	}
	cover := cleanURL(d.HeaderImage)
	if cover == "" {
		cover = cleanURL(d.CapsuleImage)
	}
	return Meta{
		Cover:       cover,
		ReleaseDate: parseReleaseDate(d.ReleaseDate.Date, d.ReleaseDate.ComingSoon),
		Developer:   joinLimited(d.Developers, "、", 128),
		Publisher:   joinLimited(d.Publishers, "、", 128),
		Genres:      mapGenres(genreNames, 255),
		Languages:   mapLanguages(d.SupportedLanguages, 128),
		Description: truncateRunes(strings.TrimSpace(d.ShortDescription), maxDescription),
	}, true
}

func cleanURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" || utf8.RuneCountInString(u) > 255 || strings.ContainsAny(u, " \t\r\n") {
		return ""
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return ""
	}
	if _, err := url.Parse(u); err != nil {
		return ""
	}
	return u
}

var (
	zhDateRe   = regexp.MustCompile(`^(\d{4})\s*年\s*(\d{1,2})\s*月\s*(\d{1,2})\s*日$`)
	enDateRe1  = regexp.MustCompile(`^(\d{1,2})\s+([A-Za-z]+)\.?,?\s+(\d{4})$`)
	enDateRe2  = regexp.MustCompile(`^([A-Za-z]+)\.?\s+(\d{1,2}),?\s+(\d{4})$`)
	htmlTagRe  = regexp.MustCompile(`<[^>]*>`)
	monthNames = map[string]time.Month{
		"jan": time.January, "feb": time.February, "mar": time.March,
		"apr": time.April, "may": time.May, "jun": time.June,
		"jul": time.July, "aug": time.August, "sep": time.September,
		"oct": time.October, "nov": time.November, "dec": time.December,
	}
)

// parseReleaseDate 把 Steam 返回的日期（如「2021 年 11 月 11 日」或「11 Nov, 2021」）转成 YYYY-MM-DD；
// 未公布或精度不够的日期返回空串。
func parseReleaseDate(raw string, comingSoon bool) string {
	if comingSoon {
		return ""
	}
	date := strings.TrimSpace(raw)
	if date == "" {
		return ""
	}
	if m := zhDateRe.FindStringSubmatch(date); m != nil {
		return formatDate(atoi(m[1]), atoi(m[2]), atoi(m[3]))
	}
	if m := enDateRe1.FindStringSubmatch(date); m != nil {
		if month, ok := parseMonth(m[2]); ok {
			return formatDate(atoi(m[3]), int(month), atoi(m[1]))
		}
	}
	if m := enDateRe2.FindStringSubmatch(date); m != nil {
		if month, ok := parseMonth(m[1]); ok {
			return formatDate(atoi(m[3]), int(month), atoi(m[2]))
		}
	}
	return ""
}

func parseMonth(name string) (time.Month, bool) {
	if len(name) < 3 {
		return 0, false
	}
	month, ok := monthNames[strings.ToLower(name[:3])]
	return month, ok
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func formatDate(year, month, day int) string {
	if year < 1970 || month < 1 || month > 12 || day < 1 || day > 31 {
		return ""
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Year() != year || int(t.Month()) != month || t.Day() != day {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
}

var genreLabels = map[string]string{
	"动作":         "动作",
	"冒险":         "冒险",
	"角色扮演":       "角色扮演",
	"策略":         "策略",
	"模拟":         "模拟经营",
	"模拟经营":       "模拟经营",
	"休闲":         "休闲",
	"体育":         "体育",
	"action":     "动作",
	"adventure":  "冒险",
	"rpg":        "角色扮演",
	"strategy":   "策略",
	"simulation": "模拟经营",
	"casual":     "休闲",
	"sports":     "体育",
}

// mapGenres 把 Steam 类型映射到远端字典 game_genre 的值，字典里没有的（如独立、抢先体验）跳过
func mapGenres(names []string, max int) string {
	out := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		label, ok := genreLabels[name]
		if !ok {
			label, ok = genreLabels[strings.ToLower(name)]
		}
		if !ok || slices.Contains(out, label) {
			continue
		}
		if len(out) > 0 && utf8.RuneCountInString(strings.Join(append(out, label), ",")) > max {
			break
		}
		out = append(out, label)
	}
	return strings.Join(out, ",")
}

// mapLanguages 从 Steam 的 supported_languages（带 HTML 标签的多语言说明）里挑出远端字典支持的语言
func mapLanguages(raw string, max int) string {
	text := htmlTagRe.ReplaceAllString(raw, "")
	if strings.TrimSpace(text) == "" {
		return ""
	}
	candidates := []struct {
		label string
		keys  []string
	}{
		{"简体中文", []string{"简体中文"}},
		{"繁体中文", []string{"繁体中文"}},
		{"日语", []string{"日语", "日文"}},
		{"英语", []string{"英语", "英文"}},
		{"韩语", []string{"韩语", "韩文"}},
	}
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		matched := false
		for _, key := range c.keys {
			if strings.Contains(text, key) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if len(out) > 0 && utf8.RuneCountInString(strings.Join(append(out, c.label), ",")) > max {
			break
		}
		out = append(out, c.label)
	}
	return strings.Join(out, ",")
}

func joinLimited(values []string, sep string, max int) string {
	parts := make([]string, 0, len(values))
	length := 0
	sepLen := utf8.RuneCountInString(sep)
	for _, raw := range values {
		value := truncateRunes(strings.TrimSpace(raw), max)
		if value == "" {
			continue
		}
		cost := utf8.RuneCountInString(value)
		if len(parts) > 0 {
			cost += sepLen
		}
		if length+cost > max {
			continue
		}
		parts = append(parts, value)
		length += cost
	}
	return strings.Join(parts, sep)
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}
