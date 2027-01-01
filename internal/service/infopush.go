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
	"unicode"
	"unicode/utf8"

	"github.com/CrazyStudent13/save-hub/internal/auth"
	"github.com/CrazyStudent13/save-hub/internal/config"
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
	Total               int `json:"total"`
	Matched             int `json:"matched"`
	Conflict            int `json:"conflict"`
	Unmatched           int `json:"unmatched"`
	Created             int `json:"created"`
	Enriched            int `json:"enriched"`
	Skipped             int `json:"skipped"`
	SkippedNotInstalled int `json:"skippedNotInstalled"` // 跳过：Steam 清单里有但本机没装（空壳）
	SkippedIncomplete   int `json:"skippedIncomplete"`   // 跳过：资料不完整，不满足同步规则
}

// 资料推送、图标上传和完整性检查的限制。
const (
	infoPushBatchSize     = 200
	iconUploadWorkers     = 4
	maxIconUploadBytes    = 2 << 20
	iconUploadTimeout     = 45 * time.Second
	iconStoragePath       = "game/icon"
	infoPushMinBaseFields = 4 // 基础资料 6 项里至少填 4 项
)

// pushAuth 取出当前登录会话；未登录时按固定规则拒绝上传。库只读时也拒绝：推送结果要记进库里。
func (s *Service) pushAuth() (base, token string, err error) {
	if err := s.store.ReadOnly(); err != nil {
		return "", "", err
	}
	s.authMu.Lock()
	base, token = s.authBaseURL, s.authToken
	s.authMu.Unlock()
	if strings.TrimSpace(token) == "" {
		return "", "", errors.New("请先登录账号后再推送资料")
	}
	return base, token, nil
}

// PushGameInfo 把一款本地游戏的资料推送给远端比对，并记下结果和推送前的本地原版。
func (s *Service) PushGameInfo(gameID string) (InfoPushResult, error) {
	gameID = strings.TrimSpace(gameID)
	g, ok := findGameByID(s.store.Library(), gameID)
	if !ok {
		return InfoPushResult{}, store.ErrNotFound
	}
	if _, _, err := s.pushAuth(); err != nil {
		return InfoPushResult{}, err
	}
	if reason := s.uploadBlockReason(g); reason != "" {
		return InfoPushResult{}, errors.New(reason)
	}
	item, err := buildInfoPushItem(g)
	if err != nil {
		return InfoPushResult{}, err
	}
	items := []auth.GameInfoPushItem{item}
	// 先补 Steam 商店资料，再按固定的完整性规则检查；不完整就不发。
	s.enrichSteamItems(items)
	if reason := infoPushIncompleteReason(items[0]); reason != "" {
		return InfoPushResult{}, fmt.Errorf("「%s」资料不完整，不能同步：%s", items[0].Name, reason)
	}

	resp, err := s.pushInfoItems(items, []string{s.gameIconFile(g)})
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

// PushSteamLibraryInfo 把本机 Steam 库清单里确实装着、资料完整的游戏资料批量发给远端比对。
// 没装（只有清单记录）和资料不完整的会跳过并计数；推送成功后把结果记到本地对应的游戏条目上。
func (s *Service) PushSteamLibraryInfo() (SteamLibraryPushResult, error) {
	if _, _, err := s.pushAuth(); err != nil {
		return SteamLibraryPushResult{}, err
	}
	if !s.uploadSourceAllowed(config.UploadSourceSteam) {
		return SteamLibraryPushResult{}, errors.New("同步规则未允许 Steam 游戏，可在「设置 → 同步 → 游戏信息同步」里调整")
	}
	apps := scan.InstalledSteamApps(s.roots.Steam)
	if len(apps) == 0 {
		if strings.TrimSpace(s.roots.Steam) == "" {
			return SteamLibraryPushResult{}, errors.New("没有找到本机 Steam 安装目录，无法同步 Steam 库游戏资料")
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
	var out SteamLibraryPushResult
	for _, app := range apps {
		if isNonGameSteamApp(app) {
			continue
		}
		// 清单里有但安装目录不存在的是空壳，按固定规则不许上传。
		if strings.TrimSpace(app.InstallDir) == "" || !installedOnDisk(app.InstallDir) {
			out.Skipped++
			out.SkippedNotInstalled++
			continue
		}
		item, ok := buildSteamLibraryPushItem(app, localized[app.AppID])
		if !ok {
			out.Skipped++
			continue
		}
		items = append(items, item)
		iconPath := iconsByAppID[app.AppID]
		if iconPath == "" {
			iconPath = s.steamAppIconFile(app.AppID)
		}
		iconPaths = append(iconPaths, iconPath)
	}
	s.enrichSteamItems(items)
	readyItems := make([]auth.GameInfoPushItem, 0, len(items))
	readyIcons := make([]string, 0, len(items))
	for i := range items {
		if infoPushIncompleteReason(items[i]) != "" {
			out.Skipped++
			out.SkippedIncomplete++
			continue
		}
		readyItems = append(readyItems, items[i])
		readyIcons = append(readyIcons, iconPaths[i])
	}
	if len(readyItems) == 0 {
		if out.Skipped == 0 {
			return SteamLibraryPushResult{}, errors.New("本机 Steam 库里没有可同步的游戏")
		}
		return SteamLibraryPushResult{}, fmt.Errorf("本机 Steam 库里没有符合同步规则的游戏（跳过 %d 款）", out.Skipped)
	}
	resp, err := s.pushInfoItems(readyItems, readyIcons)
	if err != nil {
		return SteamLibraryPushResult{}, err
	}
	out.Total = len(readyItems)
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
	if err := s.saveBulkInfoPush(readyItems, resp.Results); err != nil {
		return SteamLibraryPushResult{}, fmt.Errorf("保存推送结果失败：%w", err)
	}
	return out, nil
}

// saveBulkInfoPush 把批量推送的结果按 Steam AppID 记到本地对应的游戏条目上，列表里才看得到已同步标识。
func (s *Service) saveBulkInfoPush(items []auth.GameInfoPushItem, results []auth.GameInfoPushResult) error {
	if len(results) != len(items) {
		return fmt.Errorf("远端返回的结果数量不对：%d / %d", len(results), len(items))
	}
	byAppID := make(map[string]auth.GameInfoPushResult, len(items))
	for i, item := range items {
		if item.SteamAppID > 0 {
			byAppID[strconv.Itoa(item.SteamAppID)] = results[i]
		}
	}
	if len(byAppID) == 0 {
		return nil
	}
	now := time.Now()
	return s.store.Update(func(lib *store.Library) error {
		for i := range lib.Games {
			g := &lib.Games[i]
			appID := strings.TrimSpace(g.SteamAppID)
			if appID == "" {
				continue
			}
			res, ok := byAppID[appID]
			if !ok {
				continue
			}
			g.InfoPush = &store.InfoPushState{
				PushedAt:     now,
				Status:       res.Status,
				RemoteGameID: res.GameID,
				MatchedBy:    res.MatchedBy,
				RemoteName:   res.RemoteName,
				Original: store.InfoOriginal{
					Name:           g.Name,
					NameEdited:     g.NameEdited,
					LocalizedNames: cloneStringMap(g.LocalizedNames),
					InfoSources:    gameInfoSources(*g),
					SteamAppID:     g.SteamAppID,
				},
			}
		}
		return nil
	})
}

// pushInfoItems 把已经通过规则检查、补全过资料的条目分批发给远端比对；远端单次最多收 200 条。
func (s *Service) pushInfoItems(items []auth.GameInfoPushItem, iconPaths []string) (auth.GameInfoPushResponse, error) {
	base, token, err := s.pushAuth()
	if err != nil {
		return auth.GameInfoPushResponse{}, err
	}
	if len(items) == 0 {
		return auth.GameInfoPushResponse{}, errors.New("没有可同步的资料")
	}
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

// enrichSteamItems 给带 Steam AppID 的条目补上商店资料（改过名的 Steam 游戏也照补）；查不到就保持原样。
func (s *Service) enrichSteamItems(items []auth.GameInfoPushItem) {
	if s.steamMeta == nil {
		return
	}
	ids := make([]int, 0, len(items))
	for _, item := range items {
		if item.SteamAppID > 0 && !slices.Contains(ids, item.SteamAppID) {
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
		if items[i].SteamAppID <= 0 {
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
	id, ok := parseSteamAppID(app.AppID)
	if !ok {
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
	if id, ok := parseSteamAppID(g.SteamAppID); ok {
		item.SteamAppID = id
	}
	item.Aliases = pushAliases(g, names, primary)
	return item, nil
}

// parseSteamAppID 校验并解析 Steam AppID 字符串；不合法的按没有处理。
func parseSteamAppID(raw string) (int, bool) {
	id, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || id <= 0 || id > 2147483647 {
		return 0, false
	}
	return id, true
}

// installedOnDisk 判断安装目录此刻是否真的存在；同步规则要求游戏必须装在本机。
func installedOnDisk(dir string) bool {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return false
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

// infoPushSource 返回游戏归属的可配置同步来源类别；目前只有带有效 Steam AppID 的游戏算 Steam 类。
func infoPushSource(g store.Game) string {
	if _, ok := parseSteamAppID(g.SteamAppID); ok {
		return config.UploadSourceSteam
	}
	return ""
}

// uploadSourceAllowed 判断某个来源类别在当前同步规则里是否允许。
func (s *Service) uploadSourceAllowed(source string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.settings.Upload.EffectiveSources(), source)
}

// uploadBlockReason 返回游戏按同步规则不能推送资料的原因；能同步时返回空。
// 这里只查本机就能判断的固定规则：来源类别是否允许、游戏是否真的装在本机。
// 资料完整性要等补完 Steam 商店资料后才能检查，在真正推送时拦。
func (s *Service) uploadBlockReason(g store.Game) string {
	source := infoPushSource(g)
	if source == "" {
		return "目前只支持同步 Steam 游戏"
	}
	if !s.uploadSourceAllowed(source) {
		return "同步规则未允许 Steam 游戏，可在「设置 → 同步 → 游戏信息同步」里调整"
	}
	if !installedOnDisk(g.InstallDir) {
		return "游戏没有安装在本机（找不到安装目录），不能同步"
	}
	return ""
}

// infoPushIncompleteReason 按固定的完整性规则（方案 A）检查一条资料能否上传，完整时返回空：
// 至少一种语言同时有标题和简介（标题取主名称和别名），且封面、首发日期、开发商、发行商、
// 类型、支持语言这 6 项基础资料至少填 4 项，远端才能按语言检索和展示。
func infoPushIncompleteReason(item auth.GameInfoPushItem) string {
	desc := strings.TrimSpace(item.Description)
	if desc == "" {
		return "缺少游戏简介"
	}
	descLang := detectPushTextLang(desc)
	if descLang == "" || !pushHasTitleInLang(item, descLang) {
		return "缺少与简介同语言的标题"
	}
	filled := 0
	for _, value := range []string{item.Cover, item.ReleaseDate, item.Developer, item.Publisher, item.Genres, item.Languages} {
		if strings.TrimSpace(value) != "" {
			filled++
		}
	}
	if filled < infoPushMinBaseFields {
		return fmt.Sprintf("基础资料只有 %d 项（至少需要 %d 项）", filled, infoPushMinBaseFields)
	}
	return ""
}

// pushHasTitleInLang 判断主名称或任一别名的主要语言是不是 lang。
func pushHasTitleInLang(item auth.GameInfoPushItem, lang string) bool {
	if detectPushTextLang(item.Name) == lang {
		return true
	}
	for _, alias := range item.Aliases {
		if detectPushTextLang(alias) == lang {
			return true
		}
	}
	return false
}

// detectPushTextLang 按主要文字识别一段资料的语言，返回 zh-Hans、zh-Hant、en、ja、ko 或空。
// 判定口径和远端简介自动归类保持一致：英文按拉丁词数 × 2 计权，假名占比到 10% 才算日文。
// 本地标题和简介都是本机抓来的，简繁不做细分，汉字为主就算简体中文。
func detectPushTextLang(text string) string {
	var han, kana, hangul, latinWords int
	inLatin := false
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Hangul, r):
			hangul++
			inLatin = false
		case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			kana++
			inLatin = false
		case unicode.Is(unicode.Han, r):
			han++
			inLatin = false
		case unicode.Is(unicode.Latin, r):
			if !inLatin {
				latinWords++
			}
			inLatin = true
		default:
			inLatin = false
		}
	}
	if han+kana+hangul+latinWords == 0 {
		return ""
	}
	jaActive := kana > 0 && kana*10 >= kana+han
	japanese := 0
	chinese := han
	if jaActive {
		japanese = kana + han
		chinese = 0
	}
	korean := hangul
	english := latinWords * 2
	cjk := max(japanese, chinese, korean)
	if cjk > 0 && cjk >= english {
		if korean == cjk {
			return "ko"
		}
		if japanese == cjk {
			return "ja"
		}
		return "zh-Hans"
	}
	return "en"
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
