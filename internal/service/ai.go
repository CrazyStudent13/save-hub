package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/config"
	"github.com/CrazyStudent13/save-hub/internal/saves"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
	"github.com/CrazyStudent13/save-hub/internal/summary"
)

// AIItem 是进度卡片里的一项，比如「等级 9」「游戏时间 0038/06/12」。
type AIItem struct {
	Label  string `json:"label"`
	Value  string `json:"value"`
	Source string `json:"source,omitempty"` // 依据：哪个文件、哪个字段
}

// AIProgress 是一份存档位的 AI 解读结果：给玩家一眼看懂的简化摘要，加上置信度和说明。
type AIProgress struct {
	Title      string   `json:"title"`      // 一句话大标题，如「第 70 天 · 进度 15」
	Summary    string   `json:"summary"`    // 一两句话概括
	Items      []AIItem `json:"items"`      // 几条关键进度
	Confidence string   `json:"confidence"` // high、medium、low
	Notes      string   `json:"notes,omitempty"`
	Model      string   `json:"model,omitempty"`
	Time       string   `json:"time,omitempty"` // 解读的时候
}

// SaveSlotView 是给前端看的一个存档位：游戏里能单独读的一份存档，可能包含多个文件。
type SaveSlotView struct {
	Key       string      `json:"key"`
	Label     string      `json:"label"`
	Auto      bool        `json:"auto"`
	Primary   string      `json:"primary"` // 主要文件，做摘要/AI 时优先看它
	Files     []string    `json:"files"`   // 这个存档位里的全部文件
	Size      int64       `json:"size"`
	FileCount int         `json:"fileCount"`
	Time      string      `json:"time"`     // 最近改动的时间
	Analysis  *AIProgress `json:"analysis"` // 缓存的 AI 解读；还没解读过为 nil
}

// SnapshotSaveLayout 是一份快照整理后的存档位和其余文件（配置、日志等）。
type SnapshotSaveLayout struct {
	Slots     []SaveSlotView `json:"slots"`
	Other     []SnapshotFile `json:"other"`
	SlotLimit int            `json:"slotLimit"` // 游戏内手动存档位上限；认不出为 0
}

// SnapshotSaves 把一份备份里的文件整理成「游戏里的存档位」：一个存档位可能包含多个文件（比如觅长生），
// 配置、日志、缓存之类的放回「其他文件」。同时带上已经缓存过的 AI 解读。
func (s *Service) SnapshotSaves(gameID string, snapshotID string) (SnapshotSaveLayout, error) {
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return SnapshotSaveLayout{}, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	snap, ok := g.Snapshot(snapshotID)
	if !ok {
		return SnapshotSaveLayout{}, fmt.Errorf("%w：快照 %s", store.ErrNotFound, snapshotID)
	}
	dir := s.store.SnapshotDir(g, snap.ID)
	entries, err := archive.List(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SnapshotSaveLayout{}, errors.New("备份文件不见了，列不出里面有什么")
		}
		return SnapshotSaveLayout{}, err
	}
	files := make([]SnapshotFile, 0, len(entries))
	for _, e := range entries {
		files = append(files, SnapshotFile{Name: e.Name, Size: e.Size, Modified: e.Modified.Local().Format(TimeLayout)})
	}
	layout := saves.Analyze(saveInputs(dir, entries))
	byName := make(map[string]SnapshotFile, len(files))
	for _, f := range files {
		byName[f.Name] = f
	}
	out := SnapshotSaveLayout{
		Slots:     make([]SaveSlotView, 0, len(layout.Slots)),
		Other:     make([]SnapshotFile, 0, len(layout.Other)),
		SlotLimit: scan.SaveSlotLimit(g.Kind, g.InstallDir),
	}
	for _, o := range layout.Other {
		if f, ok := byName[o.Name]; ok {
			out.Other = append(out.Other, f)
		}
	}
	cache := s.loadAICache(gameID, snapshotID)
	for _, sl := range layout.Slots {
		v := SaveSlotView{
			Key: sl.Key, Label: sl.Label, Auto: sl.Auto, Primary: sl.Primary,
			Files: sl.Files, Size: sl.Size, FileCount: len(sl.Files), Time: sl.Time.Local().Format(TimeLayout),
		}
		if a, ok := cache[sl.Key]; ok {
			aa := a
			v.Analysis = &aa
		}
		out.Slots = append(out.Slots, v)
	}
	sort.SliceStable(out.Other, func(i, j int) bool { return out.Other[i].Name < out.Other[j].Name })
	return out, nil
}

// snapshotManualSlotCount 数一份快照里整理出了多少个手动存档位（不含自动存档）。
func (s *Service) snapshotManualSlotCount(g store.Game, snap store.Snapshot) int {
	dir := s.store.SnapshotDir(g, snap.ID)
	entries, err := archive.List(dir)
	if err != nil {
		return 0
	}
	layout := saves.Analyze(saveInputs(dir, entries))
	count := 0
	for _, sl := range layout.Slots {
		if !sl.Auto {
			count++
		}
	}
	return count
}

// saveInputs 把快照文件清单交给 saves.Analyze；图片文件顺带检查后面有没有附带存档数据。
func saveInputs(dir string, entries []archive.Entry) []saves.File {
	inputs := make([]saves.File, 0, len(entries))
	for _, e := range entries {
		inputs = append(inputs, saves.File{
			Name: e.Name, Size: e.Size, Modified: e.Modified,
			Embedded:   saves.HasEmbeddedData(filepath.Join(dir, filepath.FromSlash(e.Name))),
			ConfigOnly: saves.IsConfigOnly(filepath.Join(dir, filepath.FromSlash(e.Name))),
		})
	}
	return inputs
}

// aiCachePath 是某份快照的 AI 解读缓存文件：一个快照一个 JSON，里面按存档位 key 存。
func (s *Service) aiCachePath(gameID, snapshotID string) string {
	return filepath.Join(s.store.Root(), "ai", gameID, snapshotID+".json")
}

func (s *Service) loadAICache(gameID, snapshotID string) map[string]AIProgress {
	data, err := os.ReadFile(s.aiCachePath(gameID, snapshotID))
	if err != nil {
		return map[string]AIProgress{}
	}
	var m map[string]AIProgress
	if err := json.Unmarshal(data, &m); err != nil || m == nil {
		return map[string]AIProgress{}
	}
	return m
}

func (s *Service) saveAICache(gameID, snapshotID string, m map[string]AIProgress) error {
	path := s.aiCachePath(gameID, snapshotID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("保存 AI 结果失败：%w", err)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("保存 AI 结果失败：%w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("保存 AI 结果失败：%w", err)
	}
	return nil
}

// AI 调用的输入大小上限。用户说先不心疼 token，但也别把几 MB 的整份存档直接塞进去。
const (
	aiPromptLimit   = 60000 // 整个提示词的大致字数上限
	aiPrimaryBudget = 9000  // 主要文件的字段树最多写多少字
	aiOtherBudget   = 2200  // 其它文件最多写多少字
)

// AnalyzeSlot 用内置 AI 解读一个存档位：把文件清单和提取出的内容交给模型，要回一张简短的进度卡片，
// 缓存起来按快照 + 存档位命中。只读快照，不碰游戏里的存档。
func (s *Service) AnalyzeSlot(gameID string, snapshotID string, slotKey string) (AIProgress, error) {
	if err := s.store.Err(); err != nil {
		return AIProgress{}, err
	}
	// 库只读时解读结果存不进缓存，也别让用户白花一次调用的钱。
	if err := s.store.ReadOnly(); err != nil {
		return AIProgress{}, err
	}
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return AIProgress{}, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	snap, ok := g.Snapshot(snapshotID)
	if !ok {
		return AIProgress{}, fmt.Errorf("%w：快照 %s", store.ErrNotFound, snapshotID)
	}
	dir := s.store.SnapshotDir(g, snap.ID)
	entries, err := archive.List(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return AIProgress{}, errors.New("备份文件不见了，没法解读")
		}
		return AIProgress{}, err
	}
	layout := saves.Analyze(saveInputs(dir, entries))
	var slot *saves.Slot
	for i := range layout.Slots {
		if layout.Slots[i].Key == slotKey {
			slot = &layout.Slots[i]
			break
		}
	}
	if slot == nil {
		return AIProgress{}, errors.New("这份备份里没有这个存档位")
	}

	s.mu.Lock()
	cfg := s.settings.AI.Effective()
	s.mu.Unlock()
	if strings.TrimSpace(cfg.APIKey) == "" {
		return AIProgress{}, errors.New("还没有配置 AI 接口：先到设置 → AI 里填好接口地址、API Key 和模型")
	}

	// 串行化：同一个快照的缓存读写不会互相覆盖；同时发很多 AI 请求也容易撞限流。
	s.aiMu.Lock()
	defer s.aiMu.Unlock()

	userPrompt := buildAIPrompt(g, snap, *slot, entries, dir)
	content, err := callAIChat(cfg, aiSystemPrompt, userPrompt)
	if err != nil {
		return AIProgress{}, err
	}
	progress, err := parseAIProgress(content)
	if err != nil {
		return AIProgress{}, err
	}
	progress.Model = cfg.Model
	progress.Time = time.Now().Format(TimeLayout)
	cache := s.loadAICache(gameID, snapshotID)
	cache[slot.Key] = progress
	if err := s.saveAICache(gameID, snapshotID, cache); err != nil {
		return progress, err
	}
	return progress, nil
}

const aiSystemPrompt = `你是一个游戏存档分析助手。用户会给你一款游戏某个存档位的文件清单，以及 SaveHub 从这些存档文件里提取出来的内容（字段树、数值、概况）。
请判断这个存档目前玩到了什么程度，用玩家一眼就能看懂的方式概括。要求：
1. 只能依据给出的内容，不要编造没有出现的字段、数值或剧情。看不懂、信息不足或没有可靠依据时，降低 confidence 并在 notes 里说明。
2. 用简体中文。title 不超过 30 字，放最能代表进度的一两个事实（比如角色等级、章节、当前地图/地点、游戏内日期、已过天数、完成度等）；summary 一到两句话；items 给 2 到 5 条最有用的进度信息（label 简短，比如「等级」「游戏时间」「当前地图」；value 简短，原样保留游戏里的数值/单位；source 写明依据的文件和字段）。
3. 多个文件重复出现同一信息时去重；不要把整张字段表搬进来，只挑和进度有关的。
4. 如果内容里只有设置、日志之类的无关信息，就如实说明看不出进度。
只输出一个 JSON 对象，不要 Markdown 代码块，也不要多余解释。格式严格如下：
{"title":"...","summary":"...","items":[{"label":"...","value":"...","source":"..."}],"confidence":"high|medium|low","notes":"..."}`

// buildAIPrompt 把存档位的文件清单和提取出的内容拼成给模型看的输入。
func buildAIPrompt(g store.Game, snap store.Snapshot, slot saves.Slot, entries []archive.Entry, dir string) string {
	byName := make(map[string]archive.Entry, len(entries))
	for _, e := range entries {
		byName[e.Name] = e
	}
	var b strings.Builder
	fmt.Fprintf(&b, "游戏：%s", g.Name)
	if g.SteamAppID != "" {
		fmt.Fprintf(&b, "（Steam AppID %s）", g.SteamAppID)
	}
	fmt.Fprintf(&b, "\n存档位：%s（%d 个文件，%d 字节，最近改动 %s）\n", slot.Label, len(slot.Files), slot.Size, slot.Time.Format(TimeLayout))
	b.WriteString("文件清单：\n")
	for _, name := range slot.Files {
		if e, ok := byName[name]; ok {
			fmt.Fprintf(&b, "- %s（%d 字节，修改于 %s）\n", name, e.Size, e.Modified.Local().Format(TimeLayout))
		}
	}
	b.WriteString("\n===== SaveHub 提取出的内容 =====\n")
	for _, name := range slot.Files {
		if b.Len() >= aiPromptLimit {
			b.WriteString("\n（内容太多，后面的文件没列出来）\n")
			break
		}
		data, more, err := archive.ReadFileHead(dir, name, summaryBytes)
		if err != nil {
			fmt.Fprintf(&b, "\n### 文件 %s\n（读不出来：%v）\n", name, err)
			continue
		}
		res := summary.Parse(data, more)
		budget := aiOtherBudget
		if name == slot.Primary {
			budget = aiPrimaryBudget
		}
		if rest := aiPromptLimit - b.Len(); rest < budget {
			budget = rest
		}
		fmt.Fprintf(&b, "\n### 文件 %s\n格式：%s\n", name, aiFormatName(res.Format))
		if res.Note != "" {
			fmt.Fprintf(&b, "说明：%s\n", res.Note)
		}
		if len(res.Brief) > 0 {
			var parts []string
			for _, br := range res.Brief {
				if br.Kind == summary.List || br.Kind == summary.Object {
					parts = append(parts, fmt.Sprintf("%s=%d项", br.Name, br.Count))
				} else {
					parts = append(parts, br.Name+"="+br.Value)
				}
			}
			fmt.Fprintf(&b, "概况：%s\n", strings.Join(parts, "；"))
		}
		if outline := renderOutline(res, budget); outline != "" {
			b.WriteString("内容：\n")
			b.WriteString(outline)
			if !strings.HasSuffix(outline, "\n") {
				b.WriteByte('\n')
			}
		} else if res.Format == "" {
			b.WriteString("（认不出格式，只有文件名/大小可参考）\n")
		}
	}
	return b.String()
}

func aiFormatName(f string) string {
	switch f {
	case summary.FormatJSON:
		return "JSON"
	case summary.FormatINI:
		return "配置文件（INI/键值文本）"
	case summary.FormatText:
		return "纯文本"
	case summary.FormatNRBF:
		return ".NET BinaryFormatter 二进制"
	case summary.FormatGVAS:
		return "虚幻引擎 UE SaveGame（GVAS，已解开压缩）"
	case summary.FormatKSD:
		return "KSD/TJS 存档（柚子社 / KiriKiri，已解开压缩）"
	case summary.FormatRPGMaker:
		return "RPG Maker 存档（MV/MZ，已解开压缩）"
	}
	return "认不出"
}

// renderOutline 把摘要树写成缩进的大纲文字，控制总字数。
func renderOutline(res summary.Result, budget int) string {
	if res.Root == nil || budget <= 0 {
		return ""
	}
	var b strings.Builder
	root := res.Root
	if root.Kind == summary.Text {
		text := strings.TrimSpace(root.Value)
		rs := []rune(text)
		if len(rs) > budget {
			rs = rs[:budget]
			text = string(rs) + "…"
		}
		return text + "\n"
	}
	var walk func(n *summary.Node, depth int)
	walk = func(n *summary.Node, depth int) {
		if b.Len() >= budget {
			return
		}
		indent := strings.Repeat("  ", depth)
		name := n.Name
		switch n.Kind {
		case summary.Scalar, summary.Text:
			line := strings.TrimSpace(name + ": " + n.Value)
			if n.Name == "" {
				line = n.Value
			}
			fmt.Fprintf(&b, "%s%s\n", indent, line)
		case summary.List, summary.Object:
			kind := "列表"
			if n.Kind == summary.Object {
				kind = "对象"
				if n.Value != "" {
					kind = n.Value
				}
			}
			head := fmt.Sprintf("%s%s（%s，%d 项）", indent, name, kind, n.Count)
			if name == "" {
				head = fmt.Sprintf("%s%s（%d 项）", indent, kind, n.Count)
			}
			b.WriteString(head)
			if n.Preview != "" && len(n.Children) == 0 {
				b.WriteString("；" + n.Preview)
			}
			b.WriteByte('\n')
			if depth >= 3 {
				return
			}
			maxChildren := 12
			for i, c := range n.Children {
				if i >= maxChildren {
					fmt.Fprintf(&b, "%s  …还有 %d 项\n", indent, n.Count-maxChildren)
					break
				}
				if b.Len() >= budget {
					return
				}
				walk(&c, depth+1)
			}
		}
	}
	for i := range root.Children {
		if b.Len() >= budget {
			fmt.Fprintf(&b, "…（后面还有 %d 项）\n", len(root.Children)-i)
			break
		}
		walk(&root.Children[i], 0)
	}
	return b.String()
}

// callAIChat 调一次 OpenAI 兼容的 /chat/completions，返回第一个候选的文本。
func callAIChat(cfg config.AI, system, user string) (string, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	body := map[string]any{
		"model":       cfg.Model,
		"messages":    []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": user}},
		"temperature": 0.1,
		"max_tokens":  800,
		"stream":      false,
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("AI 接口地址不对：%w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(cfg.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("调用 AI 接口失败：%w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var parsed struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &parsed)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		if parsed.Error != nil && parsed.Error.Message != "" {
			msg = parsed.Error.Message
		}
		if r := []rune(msg); len(r) > 300 {
			msg = string(r[:300]) + "…"
		}
		return "", fmt.Errorf("AI 接口返回 %d：%s", resp.StatusCode, msg)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("AI 接口没有返回结果")
	}
	content := aiContentText(parsed.Choices[0].Message.Content)
	if strings.TrimSpace(content) == "" {
		return "", errors.New("AI 返回了空内容")
	}
	return content, nil
}

// aiContentText 取 content 字段：常见是字符串，也有接口返回分段数组。
func aiContentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

// parseAIProgress 从模型的回答里抠出 JSON 并校验、收敛长度。
func parseAIProgress(content string) (AIProgress, error) {
	text := strings.TrimSpace(content)
	// 有些模型还是爱套一层 ```json；把第一个 { 到最后一个 } 取出来。
	i := strings.Index(text, "{")
	j := strings.LastIndex(text, "}")
	if i < 0 || j <= i {
		return AIProgress{}, fmt.Errorf("AI 返回的不是 JSON：%s", truncateRunes(text, 120))
	}
	var p AIProgress
	if err := json.Unmarshal([]byte(text[i:j+1]), &p); err != nil {
		return AIProgress{}, fmt.Errorf("AI 返回的结果解析失败：%w", err)
	}
	p.Title = truncateRunes(strings.TrimSpace(p.Title), 80)
	p.Summary = truncateRunes(strings.TrimSpace(p.Summary), 400)
	p.Notes = truncateRunes(strings.TrimSpace(p.Notes), 500)
	if len(p.Items) > 8 {
		p.Items = p.Items[:8]
	}
	clean := p.Items[:0]
	for _, it := range p.Items {
		it.Label = truncateRunes(strings.TrimSpace(it.Label), 24)
		it.Value = truncateRunes(strings.TrimSpace(it.Value), 80)
		it.Source = truncateRunes(strings.TrimSpace(it.Source), 120)
		if it.Label == "" && it.Value == "" {
			continue
		}
		clean = append(clean, it)
	}
	p.Items = clean
	switch strings.ToLower(strings.TrimSpace(p.Confidence)) {
	case "high", "medium", "low":
		p.Confidence = strings.ToLower(strings.TrimSpace(p.Confidence))
	case "高":
		p.Confidence = "high"
	case "中":
		p.Confidence = "medium"
	case "低":
		p.Confidence = "low"
	default:
		p.Confidence = "medium"
	}
	if p.Title == "" && p.Summary == "" && len(p.Items) == 0 {
		return AIProgress{}, errors.New("AI 返回的结果里没有进度信息")
	}
	return p, nil
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	rs := []rune(s)
	return string(rs[:n]) + "…"
}
