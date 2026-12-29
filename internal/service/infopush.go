package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/CrazyStudent13/save-hub/internal/auth"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/steamstore"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// InfoPushMatched、InfoPushConflict、InfoPushUnmatched、InfoPushCreated 是远端资料比对的四种结论。
const (
	InfoPushMatched   = auth.GameInfoStatusMatched
	InfoPushConflict  = auth.GameInfoStatusConflict
	InfoPushUnmatched = auth.GameInfoStatusUnmatched
	InfoPushCreated   = auth.GameInfoStatusCreated
)

// InfoPushView 是给界面看的最近一次资料推送结果。
type InfoPushView struct {
	Time         string `json:"time"`
	Status       string `json:"status"` // matched：一致；conflict：有冲突；unmatched：远端未收录；created：已收录进远端
	RemoteGameID int    `json:"remoteGameId"`
	MatchedBy    string `json:"matchedBy"`
	RemoteName   string `json:"remoteName"`
}

// InfoPushResult 是一次资料推送的结果。
type InfoPushResult struct {
	GameID       string `json:"gameId"`
	Name         string `json:"name"`
	Status       string `json:"status"`
	Enriched     bool   `json:"enriched"`
	RemoteGameID int    `json:"remoteGameId"`
	MatchedBy    string `json:"matchedBy"`
	RemoteName   string `json:"remoteName"`
}

// SteamLibraryPushResult 是批量上传本机 Steam 库资料后的汇总。
type SteamLibraryPushResult struct {
	Total     int `json:"total"`
	Matched   int `json:"matched"`
	Conflict  int `json:"conflict"`
	Unmatched int `json:"unmatched"`
	Created   int `json:"created"`
	Enriched  int `json:"enriched"`
	Skipped   int `json:"skipped"`
}

// 资料推送与图标上传的批量、并发和超时限制。
const (
	infoPushBatchSize  = 200
	iconUploadWorkers  = 4
	maxIconUploadBytes = 2 << 20
	iconUploadTimeout  = 45 * time.Second
	iconStoragePath    = "game/icon"
)

// PushGameInfo 把一款本地游戏的资料推送给远端比对，并记下结果和推送前的本地原版。
func (s *Service) PushGameInfo(gameID string) (InfoPushResult, error) {
	gameID = strings.TrimSpace(gameID)
	g, ok := findGameByID(s.store.Library(), gameID)
	if !ok {
		return InfoPushResult{}, store.ErrNotFound
	}
	item, err := buildInfoPushItem(g)
	if err != nil {
		return InfoPushResult{}, err
	}

	resp, err := s.pushInfoItems([]auth.GameInfoPushItem{item}, []string{s.gameIconFile(g)})
	if err != nil {
		return InfoPushResult{}, err
	}
	res := resp.Results[0]
	state := &store.InfoPushState{
		PushedAt:     time.Now(),
		Status:       res.Status,
		RemoteGameID: res.GameID,
		MatchedBy:    res.MatchedBy,
		RemoteName:   res.RemoteName,
		Original: store.InfoOriginal{
			Name:           g.Name,
			NameEdited:     g.NameEdited,
			LocalizedNames: cloneStringMap(g.LocalizedNames),
			InfoSources:    gameInfoSources(g),
			SteamAppID:     g.SteamAppID,
		},
	}
	err = s.store.Update(func(lib *store.Library) error {
		for i := range lib.Games {
			if lib.Games[i].ID == gameID {
				lib.Games[i].InfoPush = state
				return nil
			}
		}
		return store.ErrNotFound
	})
	if err != nil {
		return InfoPushResult{}, fmt.Errorf("保存推送结果失败：%w", err)
	}
	return InfoPushResult{
		GameID:       gameID,
		Name:         res.Name,
		Status:       res.Status,
		Enriched:     res.Enriched,
		RemoteGameID: res.GameID,
		MatchedBy:    res.MatchedBy,
		RemoteName:   res.RemoteName,
	}, nil
}

// PushSteamLibraryInfo 把本机所有 Steam 库清单里已安装的游戏资料批量发给远端比对。
func (s *Service) PushSteamLibraryInfo() (SteamLibraryPushResult, error) {
	apps := scan.InstalledSteamApps(s.roots.Steam)
	if len(apps) == 0 {
		if strings.TrimSpace(s.roots.Steam) == "" {
			return SteamLibraryPushResult{}, errors.New("没有找到本机 Steam 安装目录，无法上传 Steam 库资料")
		}
		return SteamLibraryPushResult{}, errors.New("本机 Steam 库里没有找到已安装的游戏")
	}
	appIDs := make([]string, 0, len(apps))
	for _, app := range apps {
		if !isNonGameSteamApp(app) {
			appIDs = append(appIDs, app.AppID)
		}
	}
	localized := scan.SteamLocalizedNames(s.roots.Steam, appIDs)
	iconsByAppID := make(map[string]string)
	for _, g := range s.store.Library().Games {
		appID := strings.TrimSpace(g.SteamAppID)
		if appID == "" {
			continue
		}
		if _, ok := iconsByAppID[appID]; ok {
			continue
		}
		if p := s.gameIconFile(g); p != "" {
			iconsByAppID[appID] = p
		}
	}
	items := make([]auth.GameInfoPushItem, 0, len(apps))
	iconPaths := make([]string, 0, len(apps))
	skipped := 0
	for _, app := range apps {
		if isNonGameSteamApp(app) {
			continue
		}
		item, ok := buildSteamLibraryPushItem(app, localized[app.AppID])
		if !ok {
			skipped++
			continue
		}
		items = append(items, item)
		iconPath := iconsByAppID[app.AppID]
		if iconPath == "" {
			iconPath = s.steamAppIconFile(app.AppID)
		}
		iconPaths = append(iconPaths, iconPath)
	}
	if len(items) == 0 {
		return SteamLibraryPushResult{}, errors.New("本机 Steam 库里没有可上传的游戏")
	}
	resp, err := s.pushInfoItems(items, iconPaths)
	if err != nil {
		return SteamLibraryPushResult{}, err
	}
	out := SteamLibraryPushResult{Total: len(items), Skipped: skipped}
	for _, r := range resp.Results {
		switch r.Status {
		case InfoPushMatched:
			out.Matched++
		case InfoPushConflict:
			out.Conflict++
		case InfoPushUnmatched:
			out.Unmatched++
		case InfoPushCreated:
			out.Created++
		}
		if r.Enriched {
			out.Enriched++
		}
	}
	return out, nil
}

// pushInfoItems 把资料分批发给远端比对；远端单次最多收 200 条。
func (s *Service) pushInfoItems(items []auth.GameInfoPushItem, iconPaths []string) (auth.GameInfoPushResponse, error) {
	s.authMu.Lock()
	base, token := s.authBaseURL, s.authToken
	s.authMu.Unlock()
	if strings.TrimSpace(token) == "" {
		return auth.GameInfoPushResponse{}, errors.New("请先登录账号后再推送资料")
	}
	s.enrichSteamItems(items)
	client := auth.NewClient(base)
	s.uploadInfoIcons(client, token, items, iconPaths)
	var merged auth.GameInfoPushResponse
	for start := 0; start < len(items); start += infoPushBatchSize {
		end := min(start+infoPushBatchSize, len(items))
		resp, err := client.PushGameInfo(context.Background(), token, items[start:end])
		if err != nil {
			var apiErr *auth.APIError
			if errors.As(err, &apiErr) && apiErr.Code == auth.CodeUnauthorized {
				s.authMu.Lock()
				if s.authBaseURL == base && s.authToken == token {
					s.authToken = ""
					s.authUser = nil
					_ = s.saveAuthLocked(s.authConfigLocked())
				}
				s.authMu.Unlock()
				if msg := strings.TrimSpace(apiErr.Message); msg != "" {
					return auth.GameInfoPushResponse{}, errors.New(msg)
				}
				return auth.GameInfoPushResponse{}, errors.New("登录已过期，请重新登录")
			}
			return auth.GameInfoPushResponse{}, fmt.Errorf("推送失败：%w", err)
		}
		merged.Summary.Total += resp.Summary.Total
		merged.Summary.Matched += resp.Summary.Matched
		merged.Summary.Conflict += resp.Summary.Conflict
		merged.Summary.Unmatched += resp.Summary.Unmatched
		merged.Summary.Created += resp.Summary.Created
		merged.Summary.Enriched += resp.Summary.Enriched
		merged.Results = append(merged.Results, resp.Results...)
	}
	return merged, nil
}

// uploadInfoIcons 尽量把本地图标传到远端存储，并写进对应条目的 icon 字段。
// 图标只是补充资料，单个失败或超时都不拦基础资料推送。
func (s *Service) uploadInfoIcons(client *auth.Client, token string, items []auth.GameInfoPushItem, iconPaths []string) {
	if len(items) == 0 || len(iconPaths) != len(items) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), iconUploadTimeout)
	defer cancel()
	jobs := make(chan int)
	var wg sync.WaitGroup
	workers := min(iconUploadWorkers, len(items))
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				path := iconPaths[i]
				if path == "" {
					continue
				}
				info, err := os.Stat(path)
				if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxIconUploadBytes {
					continue
				}
				data, err := os.ReadFile(path)
				if err != nil || len(data) == 0 {
					continue
				}
				url, err := client.UploadFile(ctx, token, iconStoragePath, filepath.Base(path), data)
				if err != nil {
					continue
				}
				url = strings.TrimSpace(url)
				if validPushIconURL(url) {
					items[i].Icon = url
				}
			}
		}()
	}
	for i := range items {
		if iconPaths[i] != "" {
			jobs <- i
		}
	}
	close(jobs)
	wg.Wait()
}

func validPushIconURL(u string) bool {
	if u == "" || len(u) > 255 || strings.ContainsAny(u, " \t\r\n") {
		return false
	}
	return strings.HasPrefix(u, "/profile/") || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

// enrichSteamItems 给来自 Steam 且带 AppID 的条目补上商店资料；查不到就保持原样。
func (s *Service) enrichSteamItems(items []auth.GameInfoPushItem) {
	if s.steamMeta == nil {
		return
	}
	ids := make([]int, 0, len(items))
	for _, item := range items {
		if item.Source == store.InfoSourceSteam && item.SteamAppID > 0 {
			ids = append(ids, item.SteamAppID)
		}
	}
	if len(ids) == 0 {
		return
	}
	metas := s.steamMeta(ids)
	if len(metas) == 0 {
		return
	}
	for i := range items {
		if items[i].Source != store.InfoSourceSteam {
			continue
		}
		meta, ok := metas[items[i].SteamAppID]
		if !ok {
			continue
		}
		applySteamMeta(&items[i], meta)
	}
}

func applySteamMeta(item *auth.GameInfoPushItem, meta steamstore.Meta) {
	if meta.Cover != "" {
		item.Cover = meta.Cover
	}
	if meta.ReleaseDate != "" {
		item.ReleaseDate = meta.ReleaseDate
	}
	if meta.Developer != "" {
		item.Developer = meta.Developer
	}
	if meta.Publisher != "" {
		item.Publisher = meta.Publisher
	}
	if meta.Genres != "" {
		item.Genres = meta.Genres
	}
	if meta.Languages != "" {
		item.Languages = meta.Languages
	}
	if meta.Description != "" {
		item.Description = meta.Description
	}
}

// isNonGameSteamApp 认出 Steam 运行时、Proton 和 VR 组件；它们装在 Steam 库里，但不是游戏。
func isNonGameSteamApp(app scan.SteamInstalledApp) bool {
	name := strings.ToLower(strings.TrimSpace(app.Name))
	if name == "" || scan.IsNonGameName(app.Name) || name == "proton" {
		return true
	}
	for _, prefix := range []string{
		"steamworks common redistributables",
		"steam linux runtime",
		"steamvr",
		"steam controller",
		"proton ",
	} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func buildSteamLibraryPushItem(app scan.SteamInstalledApp, localized map[string]string) (auth.GameInfoPushItem, bool) {
	id, err := strconv.Atoi(strings.TrimSpace(app.AppID))
	if err != nil || id <= 0 || id > 2147483647 {
		return auth.GameInfoPushItem{}, false
	}
	primary := strings.TrimSpace(localized["schinese"])
	if primary == "" {
		primary = strings.TrimSpace(app.Name)
	}
	if primary == "" || utf8.RuneCountInString(primary) > 128 {
		return auth.GameInfoPushItem{}, false
	}
	candidates := make([]string, 0, 1+len(localized))
	candidates = append(candidates, app.Name)
	langs := make([]string, 0, len(localized))
	for lang := range localized {
		langs = append(langs, lang)
	}
	slices.Sort(langs)
	for _, lang := range langs {
		candidates = append(candidates, localized[lang])
	}
	return auth.GameInfoPushItem{
		SteamAppID: id,
		Name:       primary,
		Aliases:    buildAliases(primary, candidates),
		Source:     store.InfoSourceSteam,
	}, true
}

// buildInfoPushItem 按界面当前显示的名称整理出要推送的资料。
func buildInfoPushItem(g store.Game) (auth.GameInfoPushItem, error) {
	names := gameLocalizedNames(g)
	primary := pushPrimaryName(g, names)
	if primary == "" {
		return auth.GameInfoPushItem{}, errors.New("游戏名称为空，无法推送")
	}
	if utf8.RuneCountInString(primary) > 128 {
		return auth.GameInfoPushItem{}, errors.New("游戏名称超过 128 个字符，无法推送")
	}
	item := auth.GameInfoPushItem{
		Name:   primary,
		Source: gameInfoSources(g)[store.InfoFieldName],
	}
	if id, err := strconv.Atoi(strings.TrimSpace(g.SteamAppID)); err == nil && id > 0 && id <= 2147483647 {
		item.SteamAppID = id
	}
	item.Aliases = pushAliases(g, names, primary)
	return item, nil
}

func pushPrimaryName(g store.Game, names map[string]string) string {
	if g.NameEdited {
		return strings.TrimSpace(g.Name)
	}
	if title := strings.TrimSpace(names["schinese"]); title != "" {
		return title
	}
	return strings.TrimSpace(g.Name)
}

func pushAliases(g store.Game, names map[string]string, primary string) []string {
	candidates := make([]string, 0, 1+len(names))
	candidates = append(candidates, g.Name)
	langs := make([]string, 0, len(names))
	for lang := range names {
		langs = append(langs, lang)
	}
	slices.Sort(langs)
	for _, lang := range langs {
		candidates = append(candidates, names[lang])
	}
	return buildAliases(primary, candidates)
}

func buildAliases(primary string, candidates []string) []string {
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(primary)): true}
	out := make([]string, 0, len(candidates))
	for _, name := range candidates {
		if len(out) >= 20 {
			break
		}
		name = strings.TrimSpace(name)
		if name == "" || utf8.RuneCountInString(name) > 255 {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
	}
	return out
}

func findGameByID(lib store.Library, gameID string) (store.Game, bool) {
	for _, g := range lib.Games {
		if g.ID == gameID {
			return g, true
		}
	}
	return store.Game{}, false
}

func infoPushView(p *store.InfoPushState) *InfoPushView {
	if p == nil {
		return nil
	}
	t := ""
	if !p.PushedAt.IsZero() {
		t = p.PushedAt.Local().Format(TimeLayout)
	}
	return &InfoPushView{
		Time:         t,
		Status:       p.Status,
		RemoteGameID: p.RemoteGameID,
		MatchedBy:    p.MatchedBy,
		RemoteName:   p.RemoteName,
	}
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
